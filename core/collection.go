package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
	"vqlite/config"
	scann "vqlite/engine/go-scann"
	"vqlite/utils"

	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"
)

type Collection struct {
	Name              string
	Segments          []*Segment
	IndexType         string
	MaxSegmentId      uint64
	CollectionWorkDir string
	Dim               int
	lock              sync.RWMutex
}

// NewCollection creates a new Collection with the specified name and dimension.
//
// Parameters:
// - name: The name of the collection.
// - dim: The dimension of the collection.
//
// Returns:
// - *Collection: The newly created Collection object.
// - error: An error if the collection already exists or if the dimension is less than 0.
func NewCollection(name string, dim int) (*Collection, error) {
	dataPath := config.GlobalConfig.ServiceConfig.DataPath
	collectionPath := utils.Join(dataPath, name)
	// check if collection exists
	if _, ok := VqliteCollectionList.Get(name); ok {
		return nil, ErrAlreadyExists("collection [%s] already exists", name)
	}

	if dim < 0 {
		return nil, ErrInvalidArgument("collection dim can not be smaller than 0")
	}

	// create collection dir
	if err := utils.CreateDirPath(collectionPath); err != nil {
		return nil, err
	}

	col := &Collection{
		Name:              name,
		IndexType:         "ScaNN",
		MaxSegmentId:      0,
		Segments:          make([]*Segment, 0),
		CollectionWorkDir: collectionPath,
		Dim:               dim,
	}

	VqliteCollectionList.Add(col) // add to global collection map
	return col, nil
}

func (c *Collection) DimValue() int {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.Dim
}

// AddNewSegment adds a new segment to the collection.
//
// This function does the following:
// - Locks the collection.
// - Creates a new segment in the collection's work directory.
// - Appends the new segment to the collection.
// - Increments the global segment ID.
//
// Returns the newly created segment or nil if there was an error.
func (c *Collection) AddNewSegment() *Segment {
	segmentWorkDir := utils.Join(c.CollectionWorkDir, fmt.Sprintf("segment_%d", c.MaxSegmentId))
	newSegment, err := NewSegment(c.MaxSegmentId, segmentWorkDir, c.Dim)
	if err != nil {
		log.Error().Err(err).Msg("create new segment error")

		return nil
	}
	c.Segments = append(c.Segments, newSegment)

	// global increment segment id
	atomic.AddUint64(&c.MaxSegmentId, 1)

	return newSegment
}

// GetInsertableSegment returns the insertable segment of the Collection.
//
// It checks if the Collection is empty and if so, it adds a new segment and returns it.
// If the last segment in the Collection has reached the maximum vector size, it seals the index
// and adds a new segment as well.
// Otherwise, it returns the last segment in the Collection.
//
// Returns a pointer to the insertable segment (*Segment).
func (c *Collection) GetInsertableSegment() (*Segment, error) {
	if len(c.Segments) == 0 {
		seg := c.AddNewSegment()
		if seg == nil {
			return nil, ErrUnavailable("failed to create insertable segment")
		}
		return seg, nil
	}
	lastSegment := c.Segments[len(c.Segments)-1]
	lastSegmentStat, err := lastSegment.Statistics()
	if err != nil {
		log.Error().Err(err).Str("collection", c.Name).Uint64("segment_id", lastSegment.SegmentConfig.SegmentId).Msg("get segment statistics error")
		return nil, err
	}
	if lastSegmentStat.VectorCount >= config.GlobalConfig.ServiceConfig.SegmentVectorMaxSize {
		if err := lastSegment.Dump(); err != nil {
			return nil, err
		}
		seg := c.AddNewSegment()
		if seg == nil {
			return nil, ErrUnavailable("failed to create insertable segment")
		}
		return seg, nil
	}
	return lastSegment, nil
}

// GetSearchableSegments returns a slice of searchable segments from the collection.
//
// It iterates over the segments in the collection and appends the segments that are searchable
// to a new slice. The resulting slice of searchable segments is then returned.
//
// Returns:
// - A slice of *Segment containing the searchable segments.
func (c *Collection) GetSearchableSegments() []*Segment {
	searchableSegments := make([]*Segment, 0)
	for _, seg := range c.Segments {
		if seg.IsSearchable() {
			searchableSegments = append(searchableSegments, seg)
		}
	}
	return searchableSegments
}

// Search searches for query vectors in the collection.
//
// Parameters:
// - queryVecs: An array of query vectors to search for.
// - opt: The query options.
//
// Returns:
// - [][]SearchResult: A 2D array of search results, where each inner array represents the search results for a query vector.
// - error: An error if any occurred during the search.
func (c *Collection) Search(queryVecs []float32, opt QueryOpt) ([][]SearchResult, error) {
	c.lock.RLock()
	defer c.lock.RUnlock()

	if c.Dim <= 0 {
		return nil, ErrUnavailable("collection %s dim is 0; ensure segments with config are loaded or trained", c.Name)
	}
	searchableSegments := c.GetSearchableSegments()
	if len(searchableSegments) < 1 {
		log.Warn().Str("collection", c.Name).Msg("index currently unavailable (no searchable segments)")
		return nil, ErrUnavailable("index currently unavailable")
	}

	timeout := time.Second * time.Duration(opt.Timeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	type segmentSearchResult struct {
		results [][]scann.VidScore
		err     error
	}

	resultsCh := make(chan segmentSearchResult, len(searchableSegments))
	tempResults := make([][][]scann.VidScore, 0, len(searchableSegments))

	for _, seg := range searchableSegments {
		seg := seg
		go func() {
			searchResults, err := seg.Search(ctx, queryVecs, opt)
			resultsCh <- segmentSearchResult{results: searchResults, err: err}
		}()
	}

	for remaining := len(searchableSegments); remaining > 0; remaining-- {
		select {
		case <-ctx.Done():
			log.Warn().Err(ctx.Err()).Str("collection", c.Name).Dur("timeout", timeout).Msg("search timeout")
			return nil, ErrUnavailable("search index timeout")
		case result := <-resultsCh:
			if result.err != nil {
				log.Warn().Err(result.err).Str("collection", c.Name).Msg("search error")
				return nil, result.err
			}
			tempResults = append(tempResults, result.results)
		}
	}

	if len(tempResults) == 0 || len(tempResults[0]) == 0 {
		log.Warn().Str("collection", c.Name).Msg("index currently unavailable (no searchable segments)")
		return nil, ErrUnavailable("index currently unavailable")
	}
	// merge search results from all segments
	vecScoreResults := make([][]scann.VidScore, len(queryVecs)/c.Dim)
	for i := 0; i < len(tempResults[0]); i++ {
		for j := 0; j < len(tempResults); j++ {
			vecScoreResults[i] = append(vecScoreResults[i], tempResults[j][i]...)
		}
		// sort every results by score desc
		sort.Slice(vecScoreResults[i], func(a, b int) bool {
			return vecScoreResults[i][a].Score > vecScoreResults[i][b].Score
		})

		// keep topK results
		if opt.TopK > 0 && opt.TopK < len(vecScoreResults[i]) {
			vecScoreResults[i] = vecScoreResults[i][:opt.TopK]
		}
	}
	// convert vecScoreResults to SearchResultItem
	results := make([][]SearchResult, len(queryVecs)/c.Dim)

	for i, vecScoreResult := range vecScoreResults {
		// get vqid from db
		for _, vecScore := range vecScoreResult {
			segmentId := vecScore.From
			seg := c.GetSegmentBySegmentId(segmentId)
			if seg == nil {
				log.Warn().Str("collection", c.Name).Uint64("segment_id", segmentId).Msg("segment not found by id")
				continue
			}
			vectorId := vecScore.Vid
			docId, extra := utils.DecodeVectorId(vectorId)
			document := seg.SegmentMetadata.GetByid(int(docId))
			// document == nil means this doc is deleted
			if document == nil {
				continue
			}
			var resultMetadata map[string]interface{}
			err := json.Unmarshal(document.Data, &resultMetadata)
			if err != nil {
				continue
			}

			searchResultItem := &SearchResult{
				Vqid:     document.Vqid,
				Score:    vecScore.Score,
				Metadata: resultMetadata,
				Tag:      extra,
			}
			results[i] = append(results[i], *searchResultItem)
		}
	}
	return results, nil
}

func (c *Collection) GetSegmentBySegmentId(segmentId uint64) *Segment {
	if len(c.Segments) == 0 {
		return nil
	}
	// Fast path: if segment IDs are contiguous starting from 0,
	// segmentId can be used as index.
	lastSegment := c.Segments[len(c.Segments)-1]
	if lastSegment.SegmentConfig.SegmentId+1 == uint64(len(c.Segments)) {
		if segmentId < uint64(len(c.Segments)) {
			return c.Segments[segmentId]
		}
		return nil

	} else {
		// find the segment
		for _, s := range c.Segments {
			if s.SegmentConfig.SegmentId == segmentId {
				return s
			}
		}
		return nil
	}

}

// DeleteDocument deletes a document from the collection.
//
// It takes a string parameter vqid, which represents the unique identifier of the document to be deleted.
// It returns an integer representing the number of documents deleted.
func (c *Collection) DeleteDocument(vqid string) int {
	c.lock.RLock()
	defer c.lock.RUnlock()

	deletedCount := 0
	for _, seg := range c.Segments {
		deleted := seg.DeleteDocument(vqid)
		if deleted {
			deletedCount += 1
		}
	}
	return deletedCount
}

// UpdateDocumentMetadata updates the metadata of a document in the collection.
//
// It takes a pointer to an UpdateDocumentMetadataRequest struct as a parameter.
// The function returns an integer representing the number of documents whose metadata was updated.
func (c *Collection) UpdateDocumentMetadata(document *UpdateDocumentMetadataRequest) int {
	c.lock.RLock()
	defer c.lock.RUnlock()

	updatedCount := 0
	for _, seg := range c.Segments {
		segmentUpdatedCount := seg.UpdateDocumentMetadata(document)
		updatedCount += segmentUpdatedCount
	}
	return updatedCount
}

// GetDocumentMetadata retrieves the metadata of a document from the collection.
//
// Parameters:
//   - vqid: The unique identifier of the document.
//   - checkDuplicate: Indicates whether to check for duplicate documents.
//
// Returns:
//   - docMetadataList: A list of DocumentMetadataResult containing the metadata of the documents.
func (c *Collection) GetDocumentMetadata(vqid string, checkDuplicate bool) []DocumentMetadataResult {
	c.lock.RLock()
	defer c.lock.RUnlock()

	var docMetadataList []DocumentMetadataResult

	for _, seg := range c.Segments {
		segmentDocMetadataList := seg.GetDocumentMetadata(vqid, checkDuplicate)
		if len(segmentDocMetadataList) == 0 {
			continue
		}

		for _, docMetadata := range segmentDocMetadataList {
			var documentResult DocumentMetadataResult
			documentResult.Vqid = docMetadata.Vqid
			documentResult.SegmentId = seg.SegmentConfig.SegmentId
			_ = json.Unmarshal(docMetadata.Data, &documentResult.Data)
			docMetadataList = append(docMetadataList, documentResult)
		}

		if !checkDuplicate {
			break
		}
	}
	return docMetadataList
}

// AddDocument adds a document to the Collection.
//
// It checks if there is an insertable segment available. If not, it creates a new segment.
// Then, it adds the document to the segment.
func (c *Collection) AddDocument(document *AddDocumentRequest) error {
	c.lock.Lock()
	defer c.lock.Unlock()
	seg, err := c.GetInsertableSegment()
	if err != nil {
		return err
	}
	return seg.AddDocument(document)
}

// BatchAddDocuments adds a batch of documents to the collection.
//
// It takes a pointer to a BatchAddDocumentsRequest struct as a parameter.
// There is no return value.
func (c *Collection) BatchAddDocuments(documents *BatchAddDocumentsRequest) error {
	c.lock.Lock()
	defer c.lock.Unlock()
	seg, err := c.GetInsertableSegment()
	if err != nil {
		return err
	}
	return seg.BatchAddDocuments(documents)
}

// Statistics calculates and returns the statistics of the collection.
//
// It iterates over each segment in the collection and calculates the statistics
// for each segment. It then aggregates the segment statistics to calculate the
// statistics for the entire collection.
//
// Returns a pointer to a CollectionStatistics struct that contains the name of
// the collection, the list of segment statistics, the total number of segments,
// the total index size, and the total number of documents in the collection.
func (c *Collection) Statistics() *CollectionStatistics {
	c.lock.RLock()
	defer c.lock.RUnlock()

	collectionStatistics := &CollectionStatistics{
		CollectionName: c.Name,
		Segments:       make([]SegmentStatistics, 0),
		SegmentCount:   0,
		TotalIndexSize: 0,
		DocCount:       0,
	}
	for _, seg := range c.Segments {
		segmentStatistics, err := seg.Statistics()
		if err != nil {
			log.Error().Err(err).Str("collection", c.Name).Uint64("segment_id", seg.SegmentConfig.SegmentId).Msg("get segment statistics error")
			continue
		}
		collectionStatistics.Segments = append(collectionStatistics.Segments, *segmentStatistics)
		collectionStatistics.SegmentCount += 1
		collectionStatistics.TotalIndexSize += segmentStatistics.IndexStatistics.IndexSize
		collectionStatistics.VectorCount += uint64(segmentStatistics.VectorCount)
		collectionStatistics.DocCount += uint64(segmentStatistics.DocCount)
	}
	return collectionStatistics
}

// Train trains the Collection by iterating through its segments,
// checking if memory is enough, and training the index if necessary.
//
// Parameters:
// - numThreads: The number of threads to use for training.
// - ignoreCheck: Whether to ignore the memory check and train the index regardless.
//
// Return:
// - An error if there was an issue during training, otherwise nil.
func (c *Collection) Train(numThreads int, ignoreCheck bool) error {
	c.lock.Lock()
	defer c.lock.Unlock()

	if utils.GetCpuCount() < numThreads {
		numThreads = 0
	}

	for _, seg := range c.Segments {
		// dump segment metadata before training
		err := seg.DumpMetadata()
		if err != nil {
			log.Error().Err(err).Str("collection", c.Name).Uint64("segment_id", seg.SegmentConfig.SegmentId).Msg("dump segment metadata error before training")
			return err
		}
	}

	for _, seg := range c.Segments {
		// check if memory is enough
		segStatistics, err := seg.Statistics()
		if err != nil {
			return err
		}

		indexStatistics := &segStatistics.IndexStatistics
		// check if index need to be trained
		if indexStatistics.VidSize > 0 && indexStatistics.IndexSize < indexStatistics.VidSize {
			if !ignoreCheck {
				requiredMemorySize := uint64(float64(indexStatistics.VidSize*int64(indexStatistics.VecDim)*4) * 1.2) // estimated memory size
				availableMemory := utils.GetAvailableMemory()                                                        // available memory size
				if availableMemory < requiredMemorySize {                                                            // if available memory is not enough, skip training
					err := ErrUnavailable("not enough memory to train, require %d, availableMemory %d, segmentId %d", requiredMemorySize, availableMemory, seg.SegmentConfig.SegmentId)
					log.Error().Err(err).Str("collection", c.Name).Uint64("segment_id", seg.SegmentConfig.SegmentId).Msg("train error: insufficient memory")
					return err
				}
			}
			err := seg.Train(numThreads) // train index
			if err != nil {
				log.Error().Err(err).Str("collection", c.Name).Uint64("segment_id", seg.SegmentConfig.SegmentId).Msg("train segment error")
				return err
			}
			seg.SetHasNewIndex() // mark segment has new index
		}
	}
	return nil
}

func (c *Collection) DropIndex() error {
	c.lock.Lock()
	defer c.lock.Unlock()

	for _, seg := range c.Segments {
		err := seg.DropIndex()
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Collection) Drop() error {
	c.lock.Lock()
	defer c.lock.Unlock()

	for _, seg := range c.Segments {
		err := seg.Drop()
		if err != nil {
			return err
		}
	}
	err := utils.DeleteDir(c.CollectionWorkDir)
	if err != nil {
		return err
	}
	VqliteCollectionList.Delete(c.Name)
	return nil
}

func (c *Collection) Dump() error {
	c.lock.RLock()
	defer c.lock.RUnlock()

	for _, col := range c.Segments {
		if err := col.Dump(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Collection) DumpMetadata() error {
	c.lock.RLock()
	defer c.lock.RUnlock()

	for _, col := range c.Segments {
		if err := col.DumpMetadata(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Collection) DumpIndex() error {
	c.lock.RLock()
	defer c.lock.RUnlock()

	for _, col := range c.Segments {
		if err := col.DumpIndex(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Collection) Load() {
	c.lock.Lock()
	defer c.lock.Unlock()

	// Scan directory for all segment directories
	segmentsDirs, err := os.ReadDir(c.CollectionWorkDir)
	if err != nil {
		log.Error().Err(err).Str("collection", c.Name).Str("work_dir", c.CollectionWorkDir).Msg("load collection error")
		return
	}

	//remove useless files or dir
	segmentsDirs = utils.FilterValidSegmentDirs(segmentsDirs)
	// sort with numbers
	utils.SortFileNameAscend(segmentsDirs)

	// Build a map of valid segment IDs on disk
	diskSegmentMap := make(map[uint64]os.DirEntry)
	for _, segmentDir := range segmentsDirs {
		if !segmentDir.IsDir() {
			continue
		}
		segmentPath := utils.Join(c.CollectionWorkDir, segmentDir.Name())

		// Validate segment
		if !isValidSegment(segmentPath) {
			log.Warn().Str("collection", c.Name).Str("segment_dir", segmentDir.Name()).Msg("skipping invalid segment")
			continue
		}

		// Extract segment ID
		segmentId, err := extractSegmentId(segmentDir.Name())
		if err != nil {
			log.Warn().Err(err).Str("collection", c.Name).Str("segment_dir", segmentDir.Name()).Msg("failed to extract segment id")
			continue
		}
		diskSegmentMap[segmentId] = segmentDir
	}

	// Process existing memory segments: Sync & Prune
	var activeSegments []*Segment
	for _, seg := range c.Segments {
		if seg == nil {
			continue
		}
		id := seg.SegmentConfig.SegmentId

		// Check if exists on disk
		if _, exists := diskSegmentMap[id]; !exists {
			log.Warn().Str("collection", c.Name).Uint64("segment_id", id).Msg("segment removed from disk, detaching")
			seg.Detach()
			continue // Drop from active list
		}

		// Check for updates (TrainedAt / HasNewIndex)
		// LoadConfig checks index_meta.json vs memory. If mismatch, sets HasNewIndex.
		seg.LoadConfig()

		// If HasNewIndex (set by Train or LoadConfig), reload index
		if seg.HasNewIndex() {
			log.Info().Str("collection", c.Name).Uint64("segment_id", id).Msg("reloading index due to update")
			seg.LoadIndex()
			// If index changed, we should also reload metadata to be safe
			seg.LoadMetadata()
		}

		activeSegments = append(activeSegments, seg)

		// Remove from disk map so we know what's left is NEW
		delete(diskSegmentMap, id)
	}

	// Load New Segments (Leftovers in diskSegmentMap)
	var newSegmentDirs []os.DirEntry
	for _, dir := range diskSegmentMap {
		newSegmentDirs = append(newSegmentDirs, dir)
	}

	if len(newSegmentDirs) > 0 {
		log.Info().Str("collection", c.Name).Int("new_segment_count", len(newSegmentDirs)).Msg("loading new segments")
		newSegments := c.loadSegmentsInternal(newSegmentDirs)
		activeSegments = append(activeSegments, newSegments...)
	}

	// Finalize: Filter nil and ensure consistent dim across segments
	filtered := make([]*Segment, 0, len(activeSegments))
	var baseDim int
	for _, s := range activeSegments {
		if s == nil {
			continue
		}
		if baseDim == 0 {
			baseDim = s.SegmentConfig.Dim
		}
		if s.SegmentConfig.Dim != baseDim {
			log.Warn().Str("collection", c.Name).Uint64("segment_id", s.SegmentConfig.SegmentId).Int("seg_dim", s.SegmentConfig.Dim).Int("base_dim", baseDim).Msg("skipping segment due to dim mismatch with collection")
			continue
		}
		filtered = append(filtered, s)
	}

	// sort by SegmentId to maintain order
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].SegmentConfig.SegmentId < filtered[j].SegmentConfig.SegmentId })
	c.Segments = filtered

	if len(c.Segments) > 0 {
		// compute next MaxSegmentId as max(id)+1 to allow gaps
		maxId := c.Segments[len(c.Segments)-1].SegmentConfig.SegmentId
		c.MaxSegmentId = maxId + 1
		c.Dim = c.Segments[0].SegmentConfig.Dim
	}
}

// loadSegmentsInternal loads segments concurrently from a list of directories
func (c *Collection) loadSegmentsInternal(segmentsDirs []os.DirEntry) []*Segment {
	newSegments := make([]*Segment, 0, len(segmentsDirs))
	var mu sync.Mutex

	eg := &errgroup.Group{}
	loadConcurrency := config.GetSegmentLoadConcurrency()
	eg.SetLimit(loadConcurrency)
	log.Info().Str("collection", c.Name).Int("segment_load_concurrency", loadConcurrency).Int("segment_count", len(segmentsDirs)).Msg("starting concurrent segment load")

	for _, segmentDir := range segmentsDirs {
		segmentDir := segmentDir // capture loop variable

		eg.Go(func() error {
			segmentId, err := extractSegmentId(segmentDir.Name())
			if err != nil {
				log.Error().Err(err).Str("collection", c.Name).Str("segment_dir", segmentDir.Name()).Msg("failed to extract segment id")
				return nil // continue with other segments
			}

			segmentWorkDir := utils.Join(c.CollectionWorkDir, segmentDir.Name())
			log.Info().Str("collection", c.Name).Uint64("segment_id", segmentId).Str("work_dir", segmentWorkDir).Msg("loading new segment")

			seg, err := NewSegment(segmentId, segmentWorkDir, 0)
			if err != nil {
				log.Error().Err(err).Str("collection", c.Name).Uint64("segment_id", segmentId).Msg("failed to create segment")
				return nil // continue with other segments
			}

			seg.Load()

			mu.Lock()
			newSegments = append(newSegments, seg)
			mu.Unlock()

			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		log.Error().Err(err).Str("collection", c.Name).Msg("error loading new segments")
	}

	return newSegments
}

func (c *Collection) Detach() error {
	c.lock.Lock()
	defer c.lock.Unlock()
	for _, seg := range c.Segments {
		seg.Detach()
	}
	log.Info().Str("collection", c.Name).Msg("detached collection and removed from registry")
	VqliteCollectionList.Delete(c.Name)
	return nil

}
