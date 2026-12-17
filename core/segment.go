package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	scann "vqlite/engine/go-scann"
	"vqlite/utils"

	"github.com/rs/zerolog/log"
	"go.uber.org/atomic"
)

// SegmentConfig segment config
type SegmentConfig struct {
	SegmentId      uint64
	SegmentWorkDir string
	Dim            int
	TrainedAt      uint64
}

// SegmentIndex segment index
type SegmentIndex struct {
	VIndexC     *scann.ScaNNIndex
	hasNewIndex atomic.Bool
	isTraining  atomic.Bool
}

type Segment struct {
	SegmentConfig   SegmentConfig
	SegmentIndex    SegmentIndex
	SegmentMetadata SegmentMetadata
	Dirty           atomic.Bool
}

const (
	TrainSuccess               = 0
	SegmentConfigFileNotExists = -1
	NewSegmentErr              = -2
	SegmentConfigFileLoadErr   = -3
	TrainSegmentErr            = -4
	DumpSegmentErr             = -5
)

//var RetMsg map[int]string = map[int]string{
//	TrainSuccess:               "TrainSuccess",
//	SegmentConfigFileNotExists: "SegmentConfigFileNotExists",
//	NewSegmentErr:              "NewSegmentErr",
//	SegmentConfigFileLoadErr:   "SegmentConfigFileLoadErr",
//	TrainSegmentErr:            "TrainSegmentErr",
//	DumpSegmentErr:             "DumpSegmentErr",
//}

func TrainSegmentByCmd(segmentWorkDir string, numThreads int) int {
	// Log start of training
	log.Info().Str("work_dir", segmentWorkDir).Int("num_threads", numThreads).Msg("TrainSegmentByCmd start")

	// Derive segmentId from directory name
	dirName := utils.GetBaseName(segmentWorkDir)
	var derivedId uint64 = 0
	if strings.HasPrefix(dirName, "segment_") {
		if segmentId, err := strconv.ParseUint(strings.TrimPrefix(dirName, "segment_"), 10, 64); err == nil {
			derivedId = segmentId
		}
	}

	// Infer dim from index_meta.json
	dim := readDimFromIndexMeta(segmentWorkDir)
	// Legacy fallback: try config.gob only if meta missing
	if dim <= 0 {
		legacyConfigPath := utils.Join(segmentWorkDir, "config.gob")
		if utils.Exists(legacyConfigPath) {
			var cfg SegmentConfig
			if err := utils.Load(&cfg, legacyConfigPath); err == nil && cfg.Dim > 0 {
				dim = cfg.Dim
				log.Warn().Str("work_dir", segmentWorkDir).Uint64("segment_id", derivedId).Msg("using legacy config.gob to infer dim; consider re-dumping to write index_meta.json")
			}
		}
	}
	if dim <= 0 {
		log.Error().Str("work_dir", segmentWorkDir).Uint64("segment_id", derivedId).Msg("cannot infer dim; ensure index_meta.json exists or legacy config.gob has dim")
		return SegmentConfigFileNotExists
	}

	seg, err := NewSegment(derivedId, segmentWorkDir, dim)
	if err != nil {
		log.Error().Err(err).Str("work_dir", segmentWorkDir).Uint64("segment_id", derivedId).Int("dim", dim).Msg("new segment error")
		return NewSegmentErr
	}
	seg.LoadConfig()
	seg.LoadIndex()

	if err = seg.SegmentIndex.VIndexC.Train(numThreads); err != nil {
		log.Error().Err(err).Str("work_dir", segmentWorkDir).Uint64("segment_id", derivedId).Msg("train segment index error")
		return TrainSegmentErr
	}

	// Record train timestamp
	trainedAt := uint64(time.Now().Unix())
	seg.SegmentConfig.TrainedAt = trainedAt

	// Update index TrainedAt in memory
	if seg.SegmentIndex.VIndexC != nil {
		seg.SegmentIndex.VIndexC.TrainedAt = trainedAt
	}

	// Dump index (will use TrainedAt from VIndexC)
	if err = seg.DumpIndex(); err != nil {
		log.Error().Err(err).Str("work_dir", segmentWorkDir).Uint64("segment_id", derivedId).Msg("dump segment index error")
		return DumpSegmentErr
	}

	log.Info().Str("work_dir", segmentWorkDir).Uint64("segment_id", derivedId).Uint64("trained_at", trainedAt).Msg("train segment success")
	return TrainSuccess

}

func NewSegment(segmentId uint64, segmentWorkDir string, dim int) (*Segment, error) {
	var vIndex *scann.ScaNNIndex
	var err error
	if dim > 0 {
		vIndex, err = scann.NewScaNNIndex(segmentWorkDir, dim, segmentId)
		if err != nil {
			log.Error().Err(err).Str("work_dir", segmentWorkDir).Uint64("segment_id", segmentId).Int("dim", dim).Msg("create index error")
			return nil, err
		}
	}
	segment := &Segment{
		SegmentConfig: SegmentConfig{
			SegmentId:      segmentId,
			SegmentWorkDir: segmentWorkDir,
			Dim:            dim,
		},
		SegmentIndex: SegmentIndex{
			VIndexC:     vIndex,
			hasNewIndex: *atomic.NewBool(false),
		},
		Dirty:           *atomic.NewBool(false),
		SegmentMetadata: NewSegmentMetadata(),
	}
	log.Info().Uint64("segment_id", segmentId).Str("work_dir", segmentWorkDir).Int("dim", dim).Msg("NewSegment created")
	return segment, nil
}

func (s *Segment) Search(ctx context.Context, queryVecs []float32, opt QueryOpt) ([][]scann.VidScore, error) {
	index := s.SegmentIndex.VIndexC
	if index == nil {
		return nil, ErrUnavailable("index not initialized")
	}
	return index.Search(ctx, queryVecs, opt.TopK, opt.NProbe, opt.Reorder, opt.RerankMode())
}

func (s *Segment) BatchAddDocuments(documents *BatchAddDocumentsRequest) error {
	type pendingMetadata struct {
		vqid string
		data []byte
	}

	documentIdBase := int64(s.SegmentMetadata.Size())
	metadataItems := make([]pendingMetadata, 0, len(documents.Documents))
	vectorsIds := make([]int64, 0)
	vectors := make([][]float32, 0)

	for docOffset, document := range documents.Documents {
		documentId := documentIdBase + int64(docOffset)
		serializedMetadata, err := json.Marshal(document.Metadata)
		if err != nil {
			return WrapInternal(err, "marshal metadata for vqid %s failed", document.Vqid)
		}
		metadataItems = append(metadataItems, pendingMetadata{
			vqid: document.Vqid,
			data: serializedMetadata,
		})
		if len(document.VectorsTag) == 0 {
			for i := 0; i < len(document.Vectors); i++ {
				vectorId, err := utils.EncodeVectorId(documentId, int64(i))
				if err != nil {
					return WrapInternal(err, "encode vector id failed docId:%v, tag:%v", documentId, i)
				}
				vectorsIds = append(vectorsIds, vectorId)
				vectors = append(vectors, document.Vectors[i])
			}
		} else {
			for i, tag := range document.VectorsTag {
				vectorId, err := utils.EncodeVectorId(documentId, tag)
				if err != nil {
					return WrapInternal(err, "encode vector id failed docId:%v, tag:%v", documentId, tag)
				}
				vectorsIds = append(vectorsIds, vectorId)
				vectors = append(vectors, document.Vectors[i])
			}
		}
	}

	if s.SegmentIndex.VIndexC == nil {
		return ErrUnavailable("index not initialized")
	}
	if err := s.SegmentIndex.VIndexC.AddWithIDs(vectors, vectorsIds); err != nil {
		return err
	}
	for _, item := range metadataItems {
		s.SegmentMetadata.Add(&Metadata{
			Vqid: item.vqid,
			Data: item.data,
		})
	}
	s.Dirty.Store(true)
	return nil
}

func (s *Segment) AddDocument(document *AddDocumentRequest) error {
	documentId := int64(s.SegmentMetadata.Size())

	serializedMetadata, err := json.Marshal(document.Metadata)
	if err != nil {
		return WrapInternal(err, "marshal metadata for vqid %s failed", document.Vqid)
	}

	count := len(document.Vectors)
	vectorsIds := make([]int64, 0)
	// when vectors tag is empty, use count as tag
	if len(document.VectorsTag) == 0 {
		for i := 0; i < count; i++ {
			vectorId, err := utils.EncodeVectorId(documentId, int64(i))
			if err != nil {
				return WrapInternal(err, "encode vector id failed docId:%v, tag:%v", documentId, i)
			}
			vectorsIds = append(vectorsIds, vectorId)
		}
	} else {
		for _, tag := range document.VectorsTag {
			vectorId, err := utils.EncodeVectorId(documentId, tag)
			if err != nil {
				return WrapInternal(err, "encode vector id failed docId:%v, tag:%v", documentId, tag)
			}
			vectorsIds = append(vectorsIds, vectorId)
		}
	}

	if s.SegmentIndex.VIndexC == nil {
		return ErrUnavailable("index not initialized")
	}
	if err := s.SegmentIndex.VIndexC.AddWithIDs(document.Vectors, vectorsIds); err != nil {
		return err
	}
	s.SegmentMetadata.Add(&Metadata{
		Vqid: document.Vqid,
		Data: serializedMetadata,
	})
	s.Dirty.Store(true)
	return nil
}

func (s *Segment) DeleteDocument(vqid string) bool {
	deleted := s.SegmentMetadata.DeleteByVqid(vqid)
	if deleted {
		s.Dirty.Store(true)
		log.Debug().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("vqid", vqid).Msg("document deleted, marked segment as dirty")
	}
	return deleted
}

func (s *Segment) UpdateDocumentMetadata(document *UpdateDocumentMetadataRequest) int {
	count := s.SegmentMetadata.Update(document.Vqid, document.Metadata)
	if count > 0 {
		s.Dirty.Store(true)
		log.Debug().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("vqid", document.Vqid).Int("count", count).Msg("document metadata updated, marked segment as dirty")
	}
	return count
}

func (s *Segment) GetDocumentMetadata(vqid string, checkDuplicate bool) []*Metadata {
	var docMetadataList []*Metadata
	for i := 0; i < s.SegmentMetadata.Size(); i++ {
		if s.SegmentMetadata.GetByid(i) == nil {
			continue
		}
		if s.SegmentMetadata.GetByid(i).Vqid == vqid {
			docMetadataList = append(docMetadataList, s.SegmentMetadata.GetByid(i))
			if !checkDuplicate {
				break
			}
		}

	}

	return docMetadataList
}

func (s *Segment) IsSearchable() bool {

	if s.SegmentIndex.VIndexC == nil {
		return false
	}

	indexStatistics := s.SegmentIndex.VIndexC.Statistics()

	// INDEX > 0
	// Status in [IndexStateReady, IndexStateAdd, IndexStateDump]
	if indexStatistics.IndexSize > 0 {
		return slices.Contains(scann.SearchableStateSlice, indexStatistics.Status)
	}
	return false
}

func (s *Segment) Statistics() (*SegmentStatistics, error) {
	if s.SegmentIndex.VIndexC == nil {
		return nil, ErrUnavailable("index is nil")
	}
	indexStatistics := s.SegmentIndex.VIndexC.Statistics()
	vectorCount := indexStatistics.VidSize
	// prefer configured dim; if missing, fall back to index dim
	dim := s.SegmentConfig.Dim
	if dim <= 0 && s.SegmentIndex.VIndexC != nil {
		dim = s.SegmentIndex.VIndexC.Dim
	}
	return &SegmentStatistics{
		SegmentId:       s.SegmentConfig.SegmentId,
		Dirty:           s.Dirty.Load(),
		Dim:             dim,
		IndexStatistics: indexStatistics,
		VectorCount:     vectorCount,
		DocCount:        int64(s.SegmentMetadata.Size()),
	}, nil
}

func (s *Segment) Train(numThreads int) error {
	if !s.SegmentIndex.isTraining.CompareAndSwap(false, true) {
		return ErrConflict("segment is training")
	}

	if err := s.DumpMetadata(); err != nil { // dump segment metadata and raw data
		log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("dump segment metadata error")
		s.SegmentIndex.isTraining.Store(false)
		return err
	}

	cmd := s.createTrainCmd(numThreads)
	if cmd == nil {
		log.Error().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("failed to create train command")
		s.SegmentIndex.isTraining.Store(false)
		return ErrInternal("failed to create train command")
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("failed to start command")
		s.SegmentIndex.isTraining.Store(false)
		return err
	}
	if err := cmd.Wait(); err != nil {
		log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("failed to wait command")

		exitError, ok := err.(*exec.ExitError)
		if !ok || exitError.ExitCode() != TrainSuccess {
			s.SegmentIndex.isTraining.Store(false)
			return err
		}
	}

	// After successful training, update TrainedAt timestamp
	trainedAt := uint64(time.Now().Unix())
	s.SegmentConfig.TrainedAt = trainedAt
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Uint64("trained_at", trainedAt).Msg("training completed, updated TrainedAt")

	s.SegmentIndex.isTraining.Store(false)
	s.SetHasNewIndex()
	s.Dirty.Store(false) // Training and dumping completed, mark as clean
	s.LoadIndex()
	return nil
}
func (s *Segment) DropIndex() error {
	if s.SegmentIndex.VIndexC == nil {
		return nil
	}
	s.SegmentIndex.VIndexC.Destroy()
	// avoid later accidental calls on a destroyed handle
	s.SegmentIndex.VIndexC = nil
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("drop index success")
	return nil
}

func (s *Segment) Drop() error {
	// delete all metadata
	err := utils.DeleteDir(s.SegmentConfig.SegmentWorkDir)
	if err != nil {
		return err
	}
	// delete index
	err = s.DropIndex()
	if err != nil {
		return err
	}
	return nil
}

func (s *Segment) Detach() {
	if s.SegmentIndex.VIndexC == nil {
		return
	}
	s.SegmentIndex.VIndexC.Destroy()
	// avoid later accidental calls on a destroyed handle
	s.SegmentIndex.VIndexC = nil
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("detach index success")

}

func (s *Segment) DumpMetadata() error {
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("dump segment metadata")

	// create segment dir
	if err := utils.CreateDirPath(s.SegmentConfig.SegmentWorkDir); err != nil {
		return err
	}

	return s.dumpMetadataInternal()
}

func (s *Segment) dumpMetadataInternal() error {

	if !s.Dirty.Load() {
		log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Msg("segment metadata not dirty, skipping dump")
		return nil
	}

	segmentMetadataSerializeFilename := utils.Join(s.SegmentConfig.SegmentWorkDir, "metadata.gob")
	s.SegmentMetadata.metadataRwLock.RLock()
	err := utils.Dump(s.SegmentMetadata.metadata, segmentMetadataSerializeFilename)
	if err == nil {
		s.Dirty.Store(false)
	}
	s.SegmentMetadata.metadataRwLock.RUnlock()
	if err != nil {
		log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("file", segmentMetadataSerializeFilename).Msg("dump segment metadata error")
	}

	return err
}

func (s *Segment) DumpIndex() error {
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("dump segment index")

	// create segment dir
	if err := utils.CreateDirPath(s.SegmentConfig.SegmentWorkDir); err != nil {
		return err
	}

	err := s.dumpIndexInternal()

	return err
}

func (s *Segment) dumpIndexInternal() error {
	if s.SegmentIndex.VIndexC == nil {
		return ErrUnavailable("index not initialized")
	}
	return s.SegmentIndex.VIndexC.Dump()
}

func (s *Segment) Dump() error {

	// create segment dir
	if err := utils.CreateDirPath(s.SegmentConfig.SegmentWorkDir); err != nil {
		log.Error().Err(err).Msg("create dir error")
		return err
	}

	// dump segment metadata
	if err := s.dumpMetadataInternal(); err != nil {
		log.Error().Err(err).Msg("dump segment metadata error")
		return err
	}
	log.Info().Msg("dump segment metadata success")

	// dump segment index
	if err := s.dumpIndexInternal(); err != nil {
		log.Error().Err(err).Msg("dump segment index error")
		return err
	}
	log.Info().Msg("dump segment index success")
	return nil
}

func (s *Segment) LoadConfig() {
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("load segment config")

	segmentWorkDir := s.SegmentConfig.SegmentWorkDir
	// Always override WorkDir and SegmentId based on folder name so renames/copies work
	dirName := utils.GetBaseName(segmentWorkDir)
	if strings.HasPrefix(dirName, "segment_") {
		if segmentId, err := strconv.ParseUint(strings.TrimPrefix(dirName, "segment_"), 10, 64); err == nil {
			s.SegmentConfig.SegmentId = segmentId
		}
	}
	s.SegmentConfig.SegmentWorkDir = segmentWorkDir

	// Read full index_meta.json if available
	meta := readIndexMetaFromFile(segmentWorkDir)
	if meta != nil {
		// Check TrainedAt consistency.
		// Trigger reload if:
		//   1. Both are non-zero and differ (index was retrained externally), OR
		//   2. Memory has no TrainedAt (0) but disk now has one (segment was trained/replaced externally)
		diskTrainedAt := meta.TrainedAt
		memTrainedAt := s.SegmentConfig.TrainedAt
		trainedAtChanged := diskTrainedAt != 0 &&
			(memTrainedAt != diskTrainedAt) // covers both 0→N and M→N cases
		if trainedAtChanged {
			log.Warn().Uint64("segment_id", s.SegmentConfig.SegmentId).
				Uint64("memory_trained_at", memTrainedAt).
				Uint64("disk_trained_at", diskTrainedAt).
				Msg("TrainedAt mismatch detected, index may have been updated externally, will reload index")
			s.SetHasNewIndex()
		}

		// Update config from meta
		s.SegmentConfig.TrainedAt = meta.TrainedAt

		// Infer Dim from index_meta.json, leave as-is if already set
		if s.SegmentConfig.Dim <= 0 && meta.Dim > 0 {
			s.SegmentConfig.Dim = meta.Dim
			log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Int("dim", meta.Dim).Msg("inferred segment dim from index_meta.json")
		}
	} else {
		// Legacy fallback for very old dumps
		legacyConfigPath := utils.Join(segmentWorkDir, "config.gob")
		if utils.Exists(legacyConfigPath) {
			var cfg SegmentConfig
			if err := utils.Load(&cfg, legacyConfigPath); err == nil && cfg.Dim > 0 {
				s.SegmentConfig.Dim = cfg.Dim
				log.Warn().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("using legacy config.gob to infer dim; consider re-dumping to write index_meta.json")
			}
		}
	}
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).
		Str("work_dir", s.SegmentConfig.SegmentWorkDir).
		Int("dim", s.SegmentConfig.Dim).
		Uint64("trained_at", s.SegmentConfig.TrainedAt).
		Msg("final segment config")
}

func (s *Segment) LoadMetadata() {
	log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Msg("load segment metadata")
	segmentMetadataSerializeFilename := utils.Join(s.SegmentConfig.SegmentWorkDir, "metadata.gob")
	if !utils.Exists(segmentMetadataSerializeFilename) {
		log.Error().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("file", segmentMetadataSerializeFilename).Msg("segment metadata file not exist")
		return
	}
	segmentWorkDirTemp := s.SegmentConfig.SegmentWorkDir

	err := utils.Load(&s.SegmentMetadata.metadata, segmentMetadataSerializeFilename)

	if err != nil {
		log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("file", segmentMetadataSerializeFilename).Msg("load segment metadata error")
	}
	// serialize will load SegmentWorkDir, but it may be not real dir, so we need to reset it
	s.SegmentConfig.SegmentWorkDir = segmentWorkDirTemp
}

func (s *Segment) LoadIndex() {
	if s.SegmentIndex.VIndexC == nil {
		log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Int("dim", s.SegmentConfig.Dim).Msg("load segment index: new index")

		newIndex, err := scann.NewScaNNIndex(s.SegmentConfig.SegmentWorkDir, s.SegmentConfig.Dim, s.SegmentConfig.SegmentId)
		if err != nil {
			log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Int("dim", s.SegmentConfig.Dim).Msg("create index error")
		}
		s.SegmentIndex.VIndexC = newIndex
		if newIndex != nil && s.SegmentConfig.Dim <= 0 {
			// keep config in sync with actual index dim inferred from index_meta.json
			s.SegmentConfig.Dim = newIndex.Dim
		}

	} else if s.SegmentIndex.VIndexC != nil && s.HasNewIndex() {
		log.Info().Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Int("dim", s.SegmentConfig.Dim).Msg("load segment index: replace index")

		// load new index
		newIndex, err := scann.NewScaNNIndex(s.SegmentConfig.SegmentWorkDir, s.SegmentConfig.Dim, s.SegmentConfig.SegmentId)
		if err != nil {
			log.Error().Err(err).Uint64("segment_id", s.SegmentConfig.SegmentId).Str("work_dir", s.SegmentConfig.SegmentWorkDir).Int("dim", s.SegmentConfig.Dim).Msg("create index error")
		}
		// destroy replace old index and replace it
		oldIndexC := s.SegmentIndex.VIndexC
		s.SegmentIndex.VIndexC = newIndex
		oldIndexC.Destroy()
		if newIndex != nil && s.SegmentConfig.Dim <= 0 {
			// keep config in sync with actual index dim inferred from index_meta.json
			s.SegmentConfig.Dim = newIndex.Dim
		}
		s.SetNoNewIndex()
	}
}

func (s *Segment) Load() {
	s.LoadConfig()
	s.LoadIndex()
	s.LoadMetadata()
}

func (s *Segment) SetHasNewIndex() {
	s.SegmentIndex.hasNewIndex.Store(true)
}
func (s *Segment) SetNoNewIndex() {
	s.SegmentIndex.hasNewIndex.Store(false)
}
func (s *Segment) HasNewIndex() bool {
	return s.SegmentIndex.hasNewIndex.Load()
}

// readDimFromIndexMeta reads engine index_meta.json to infer vector dimension
func readDimFromIndexMeta(workDir string) int {
	meta := readIndexMetaFromFile(workDir)
	if meta == nil {
		return 0
	}
	return meta.Dim
}

// readIndexMetaFromFile reads the complete index_meta.json file
func readIndexMetaFromFile(workDir string) *indexMetaConfig {
	metaPath := filepath.Join(workDir, "index_meta.json")
	f, err := os.Open(metaPath)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var v indexMetaConfig
	if err := json.NewDecoder(f).Decode(&v); err != nil {
		return nil
	}
	if v.Dim <= 0 {
		return nil
	}
	return &v
}

// indexMetaConfig represents the structure of index_meta.json
type indexMetaConfig struct {
	Dim       int    `json:"dim"`
	TrainedAt uint64 `json:"trained_at"`
}

// isValidSegment checks if a segment directory is valid and can be loaded
func isValidSegment(segmentDir string) bool {
	// Check if metadata.gob exists
	metadataPath := filepath.Join(segmentDir, "metadata.gob")
	if !utils.Exists(metadataPath) {
		return false
	}

	// Check if index_meta.json exists and is valid
	meta := readIndexMetaFromFile(segmentDir)
	if meta == nil || meta.Dim <= 0 {
		// Try legacy config.gob as fallback
		legacyConfigPath := filepath.Join(segmentDir, "config.gob")
		if !utils.Exists(legacyConfigPath) {
			return false
		}
		var cfg SegmentConfig
		if err := utils.Load(&cfg, legacyConfigPath); err != nil || cfg.Dim <= 0 {
			return false
		}
	}

	return true
}

// extractSegmentId extracts segment ID from segment directory name
func extractSegmentId(segmentDirName string) (uint64, error) {
	if !strings.HasPrefix(segmentDirName, "segment_") {
		return 0, fmt.Errorf("invalid segment directory name: %s", segmentDirName)
	}
	segmentId, err := strconv.ParseUint(strings.TrimPrefix(segmentDirName, "segment_"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse segment id from %s: %w", segmentDirName, err)
	}
	return segmentId, nil
}
