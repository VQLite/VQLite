package core

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"vqlite/config"
	"vqlite/utils"

	"github.com/rs/zerolog/log"
)

//func init() {
//	LoadCollections()
//}

func Statistics() *VQLiteStatistics {

	vqliteStatistics := &VQLiteStatistics{
		Collections:     make([]CollectionStatistics, 0),
		CollectionCount: 0,
		TotalIndexSize:  0,
		DocCount:        0,
	}
	for _, col := range VqliteCollectionList.List() {
		collectionStatistics := col.Statistics()
		vqliteStatistics.Collections = append(vqliteStatistics.Collections, *collectionStatistics)
		vqliteStatistics.CollectionCount += 1
		vqliteStatistics.TotalIndexSize += collectionStatistics.TotalIndexSize
		vqliteStatistics.DocCount += collectionStatistics.DocCount
	}
	return vqliteStatistics
}

func ValidateSearchOpt(opt QueryOpt) error {
	if opt.Rerank != nil && (*opt.Rerank < RerankOff || *opt.Rerank > RerankFull) {
		return ErrInvalidArgument("rerank must be 0 (off), 1 (single), or 2 (full), got %d", *opt.Rerank)
	}
	return nil
}

func SearchCollection(collectionName string, vecs [][]float32, opt QueryOpt) ([][]SearchResult, error) {
	if collectionName == "" {
		return nil, ErrInvalidArgument("collection name is empty")
	}
	if len(vecs) == 0 {
		return nil, ErrInvalidArgument("vectors is empty")
	}
	if err := ValidateSearchOpt(opt); err != nil {
		return nil, err
	}

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		err := CheckCollection(collectionName)
		if err != nil {
			return nil, err
		}
		go func() {
			err := LoadCollection(collectionName)
			if err != nil {
				log.Error().Err(err).Str("collection", collectionName).Msg("load collection after search miss failed")
				return
			}
		}()
		return nil, ErrUnavailable("collection [%s] is loading", collectionName)
	}
	dim := collection.DimValue()
	if dim <= 0 {
		return nil, ErrUnavailable("collection [%s] dim is 0; please ensure it is trained or loaded correctly", collectionName)
	}
	for i, v := range vecs {
		if len(v) == 0 {
			return nil, ErrInvalidArgument("query vector %d is empty", i)
		}
		if len(v) != dim {
			return nil, ErrInvalidArgument("query vector %d has dim %d, expected %d", i, len(v), dim)
		}
	}

	flattenedVectors := utils.FlattenFloat32Slice(vecs)
	CheckSearchOpt(&opt)
	return collection.Search(flattenedVectors, opt)
}

func SearchMultipleCollections(collectionNames []string, vecs [][]float32, opt QueryOpt) ([][]SearchResult, error) {
	// use go search multiple collections
	if len(collectionNames) == 0 {
		return nil, ErrInvalidArgument("collection names is empty")
	}
	if err := ValidateSearchOpt(opt); err != nil {
		return nil, err
	}
	// Apply defaults early so that TopK is valid for the merge/truncation below.
	// SearchCollection also calls CheckSearchOpt internally, which is idempotent.
	CheckSearchOpt(&opt)

	type searchResult struct {
		collectionName string
		results        [][]SearchResult
	}
	var allSearchResults []searchResult
	for _, collectionName := range collectionNames {
		result, err := SearchCollection(collectionName, vecs, opt)
		if err != nil {
			return nil, fmt.Errorf("search collection [%s] failed: %w", collectionName, err)
		}
		allSearchResults = append(allSearchResults, searchResult{
			collectionName: collectionName,
			results:        result,
		})
	}
	// 合并所有集合的结果
	queryCount := len(vecs)
	mergedResults := make([][]SearchResult, queryCount)
	for i := 0; i < queryCount; i++ {
		var tempResults []SearchResult

		for _, searchRes := range allSearchResults {
			if i < len(searchRes.results) {
				tempResults = append(tempResults, searchRes.results[i]...)
			}
		}
		sort.Slice(tempResults, func(a, b int) bool {
			return tempResults[a].Score > tempResults[b].Score
		})
		if len(tempResults) > opt.TopK {
			tempResults = tempResults[:opt.TopK]
		}
		mergedResults[i] = tempResults
	}
	return mergedResults, nil
}

func CheckSearchOpt(opt *QueryOpt) {
	if opt.TopK == 0 {
		opt.TopK = 30
	}
	if opt.Timeout == 0 {
		opt.Timeout = 60
	}
	if opt.NProbe == 0 {
		opt.NProbe = 128
	}
	if opt.Reorder == 0 {
		opt.Reorder = 128
	}
	if opt.Rerank == nil && os.Getenv("VQINDEX_RERANK") == "" {
		opt.Rerank = IntPtr(RerankFull)
	}
}

func CreateCollection(collectionName string, dim int) (*Collection, error) {
	if collectionName == "" {
		return nil, ErrInvalidArgument("collection name is empty")
	}
	if dim <= 0 {
		return nil, ErrInvalidArgument("dim must be greater than 0")
	}
	_, ok := VqliteCollectionList.Get(collectionName)
	if ok {
		return nil, ErrAlreadyExists("collection [%s] already exists", collectionName)
	}
	col, err := NewCollection(collectionName, dim)
	if err != nil {
		return nil, err
	}
	return col, nil
}

func DropCollection(collectionName string) error {
	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	err := collection.Drop()
	if err != nil {
		return err
	}
	return nil
}

func AddDocument(collectionName string, doc *AddDocumentRequest) error {
	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	if doc.Vqid == "" {
		return ErrInvalidArgument("vqid is empty")
	}
	if len(doc.Vectors) == 0 {
		return ErrInvalidArgument("vectors is empty")
	}
	dim := collection.DimValue()
	if dim <= 0 {
		return ErrUnavailable("collection [%s] dim is 0; cannot add vectors yet", collectionName)
	}
	for i, v := range doc.Vectors {
		if len(v) != dim {
			return ErrInvalidArgument("vector %d dim %d != collection dim %d", i, len(v), dim)
		}
	}
	if len(doc.VectorsTag) > 0 && len(doc.VectorsTag) != len(doc.Vectors) {
		return ErrInvalidArgument("vectors_tag length %d must equal vectors length %d", len(doc.VectorsTag), len(doc.Vectors))
	}
	return collection.AddDocument(doc)
}

func BatchAddDocuments(collectionName string, documents *BatchAddDocumentsRequest) error {
	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	if len(documents.Documents) == 0 {
		return ErrInvalidArgument("documents is empty")
	}
	dim := collection.DimValue()
	if dim <= 0 {
		return ErrUnavailable("collection [%s] dim is 0; cannot add vectors yet", collectionName)
	}
	for di, doc := range documents.Documents {
		if doc.Vqid == "" {
			return ErrInvalidArgument("document %d vqid is empty", di)
		}
		if len(doc.Vectors) == 0 {
			return ErrInvalidArgument("document %d vectors is empty", di)
		}
		for vi, v := range doc.Vectors {
			if len(v) != dim {
				return ErrInvalidArgument("document %d vector %d dim %d != collection dim %d", di, vi, len(v), dim)
			}
		}
		if len(doc.VectorsTag) > 0 && len(doc.VectorsTag) != len(doc.Vectors) {
			return ErrInvalidArgument("document %d vectors_tag length %d must equal vectors length %d", di, len(doc.VectorsTag), len(doc.Vectors))
		}
	}

	return collection.BatchAddDocuments(documents)
}

func DeleteDocument(collectionName string, vqid string) (int, error) {

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return 0, ErrNotFound("collection [%s] not exists", collectionName)
	}
	if vqid == "" {
		return 0, ErrInvalidArgument("vqid is empty")
	}
	deletedCount := collection.DeleteDocument(vqid)
	return deletedCount, nil
}

func UpdateDocumentMetadata(collectionName string, doc *UpdateDocumentMetadataRequest) (int, error) {
	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return 0, ErrNotFound("collection [%s] not exists", collectionName)
	}
	if doc.Vqid == "" {
		return 0, ErrInvalidArgument("vqid is empty")
	}
	updatedCount := collection.UpdateDocumentMetadata(doc)
	return updatedCount, nil
}

func GetDocumentMetadata(collectionName string, vqid string, checkDuplicate bool) ([]DocumentMetadataResult, error) {
	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return nil, ErrNotFound("collection [%s] not exists", collectionName)
	}
	return collection.GetDocumentMetadata(vqid, checkDuplicate), nil
}

func DumpCollection(collectionName string) error {

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	return collection.Dump()
}
func DumpCollectionMetadata(collectionName string) error {

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	return collection.DumpMetadata()
}

func DumpCollectionIndex(collectionName string) error {

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	return collection.DumpIndex()
}

func TrainCollection(collectionName string, numThreads int, ignoreCheck bool) error {

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	err := collection.Train(numThreads, ignoreCheck) // train index and dump to disk
	if err != nil {
		return err
	}
	runtime.GC() // force gc
	return nil
}

func CheckCollection(collectionName string) error {

	dataPath := config.GlobalConfig.ServiceConfig.DataPath
	collectionPath := utils.Join(dataPath, collectionName)
	if !utils.Exists(collectionPath) {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	return nil
}
func LoadCollection(collectionName string) error {
	col, ok := VqliteCollectionList.Get(collectionName)
	// if collection not exist, create new collection , else load last segment.
	log.Info().Str("collection", collectionName).Bool("loaded", ok).Msg("load collection requested")
	if !ok {
		newCol, err := NewCollection(collectionName, 0)
		if err != nil {
			return err
		}
		newCol.Load()
	} else {
		// Check for segments with new index (HasNewIndex flag) and scan directory for new segments
		col.Load()
	}
	return nil
}

func DetachCollection(collectionName string) error {

	collection, ok := VqliteCollectionList.Get(collectionName)
	if !ok {
		return ErrNotFound("collection [%s] not exists", collectionName)
	}
	return collection.Detach()

}

func LoadAllCollections() {
	dataPath := config.GlobalConfig.ServiceConfig.DataPath
	collectionNames, err := os.ReadDir(dataPath)
	if err != nil {
		return
	}
	for _, collectionName := range collectionNames {
		if collectionName.IsDir() {
			col, err := NewCollection(collectionName.Name(), 0)
			if err != nil {
				continue
			}
			col.Load()
		}
	}

}
