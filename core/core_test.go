package core

import (
	"fmt"
	"testing"
	"vqlite/config"
	vqlerrors "vqlite/errors"
)

func withEmptyCollectionList(t *testing.T) {
	t.Helper()

	VqliteCollectionList.lock.Lock()
	oldCollections := VqliteCollectionList.Collections
	VqliteCollectionList.Collections = make(map[string]*Collection)
	VqliteCollectionList.lock.Unlock()

	t.Cleanup(func() {
		VqliteCollectionList.lock.Lock()
		VqliteCollectionList.Collections = oldCollections
		VqliteCollectionList.lock.Unlock()
	})
}

func assertErrorKind(t *testing.T, err error, want vqlerrors.Kind) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", want)
	}
	if got := vqlerrors.KindOf(err); got != want {
		t.Fatalf("KindOf(%v) = %q, want %q", err, got, want)
	}
}

func TestSearchCollectionValidationReturnsTypedErrors(t *testing.T) {
	withEmptyCollectionList(t)

	_, err := SearchCollection("", [][]float32{{1, 2, 3}}, QueryOpt{})
	assertErrorKind(t, err, vqlerrors.InvalidArgument)

	VqliteCollectionList.Add(&Collection{Name: "docs", Dim: 3})

	_, err = SearchCollection("docs", [][]float32{{1, 2}}, QueryOpt{})
	assertErrorKind(t, err, vqlerrors.InvalidArgument)

	_, err = SearchCollection("docs", [][]float32{{1, 2, 3}}, QueryOpt{})
	assertErrorKind(t, err, vqlerrors.Unavailable)
}

func TestTopLevelCollectionOperationsValidateMissingCollection(t *testing.T) {
	withEmptyCollectionList(t)

	tests := []struct {
		name string
		fn   func() error
	}{
		{name: "drop", fn: func() error { return DropCollection("missing") }},
		{name: "add document", fn: func() error { return AddDocument("missing", &AddDocumentRequest{Vqid: "doc"}) }},
		{name: "batch add", fn: func() error { return BatchAddDocuments("missing", &BatchAddDocumentsRequest{}) }},
		{name: "dump", fn: func() error { return DumpCollection("missing") }},
		{name: "dump metadata", fn: func() error { return DumpCollectionMetadata("missing") }},
		{name: "dump index", fn: func() error { return DumpCollectionIndex("missing") }},
		{name: "train", fn: func() error { return TrainCollection("missing", 1, true) }},
		{name: "detach", fn: func() error { return DetachCollection("missing") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertErrorKind(t, tt.fn(), vqlerrors.NotFound)
		})
	}

	if _, err := DeleteDocument("missing", "doc"); err == nil {
		t.Fatal("DeleteDocument() expected error")
	} else {
		assertErrorKind(t, err, vqlerrors.NotFound)
	}
	if _, err := UpdateDocumentMetadata("missing", &UpdateDocumentMetadataRequest{Vqid: "doc"}); err == nil {
		t.Fatal("UpdateDocumentMetadata() expected error")
	} else {
		assertErrorKind(t, err, vqlerrors.NotFound)
	}
	if _, err := GetDocumentMetadata("missing", "doc", false); err == nil {
		t.Fatal("GetDocumentMetadata() expected error")
	} else {
		assertErrorKind(t, err, vqlerrors.NotFound)
	}
}

func TestTopLevelDocumentValidation(t *testing.T) {
	withEmptyCollectionList(t)
	VqliteCollectionList.Add(&Collection{Name: "docs", Dim: 2})

	assertErrorKind(t, AddDocument("docs", &AddDocumentRequest{Vectors: [][]float32{{1, 2}}}), vqlerrors.InvalidArgument)
	assertErrorKind(t, AddDocument("docs", &AddDocumentRequest{Vqid: "doc"}), vqlerrors.InvalidArgument)
	assertErrorKind(t, AddDocument("docs", &AddDocumentRequest{Vqid: "doc", Vectors: [][]float32{{1}}}), vqlerrors.InvalidArgument)
	assertErrorKind(t, AddDocument("docs", &AddDocumentRequest{Vqid: "doc", Vectors: [][]float32{{1, 2}}, VectorsTag: []int64{1, 2}}), vqlerrors.InvalidArgument)

	assertErrorKind(t, BatchAddDocuments("docs", &BatchAddDocumentsRequest{}), vqlerrors.InvalidArgument)
	assertErrorKind(t, BatchAddDocuments("docs", &BatchAddDocumentsRequest{Documents: []AddDocumentRequest{{Vectors: [][]float32{{1, 2}}}}}), vqlerrors.InvalidArgument)
	assertErrorKind(t, BatchAddDocuments("docs", &BatchAddDocumentsRequest{Documents: []AddDocumentRequest{{Vqid: "doc"}}}), vqlerrors.InvalidArgument)
	assertErrorKind(t, BatchAddDocuments("docs", &BatchAddDocumentsRequest{Documents: []AddDocumentRequest{{Vqid: "doc", Vectors: [][]float32{{1}}}}}), vqlerrors.InvalidArgument)
	assertErrorKind(t, BatchAddDocuments("docs", &BatchAddDocumentsRequest{Documents: []AddDocumentRequest{{Vqid: "doc", Vectors: [][]float32{{1, 2}}, VectorsTag: []int64{1, 2}}}}), vqlerrors.InvalidArgument)

	if _, err := DeleteDocument("docs", ""); err == nil {
		t.Fatal("DeleteDocument empty vqid expected error")
	} else {
		assertErrorKind(t, err, vqlerrors.InvalidArgument)
	}
	if _, err := UpdateDocumentMetadata("docs", &UpdateDocumentMetadataRequest{}); err == nil {
		t.Fatal("UpdateDocumentMetadata empty vqid expected error")
	} else {
		assertErrorKind(t, err, vqlerrors.InvalidArgument)
	}
}

func TestSearchMultipleCollectionsValidation(t *testing.T) {
	_, err := SearchMultipleCollections(nil, [][]float32{{1}}, QueryOpt{})
	assertErrorKind(t, err, vqlerrors.InvalidArgument)
}

func TestCheckCollection(t *testing.T) {
	oldConfig := config.GlobalConfig
	config.GlobalConfig = &config.Config{ServiceConfig: config.ServiceConfig{DataPath: t.TempDir()}}
	t.Cleanup(func() { config.GlobalConfig = oldConfig })

	assertErrorKind(t, CheckCollection("missing"), vqlerrors.NotFound)
}

func TestStatisticsUsesCollectionListSnapshot(t *testing.T) {
	withEmptyCollectionList(t)

	VqliteCollectionList.Add(&Collection{Name: "a", Dim: 3})
	VqliteCollectionList.Add(&Collection{Name: "b", Dim: 4})

	stats := Statistics()
	if stats.CollectionCount != 2 {
		t.Fatalf("CollectionCount = %d, want 2", stats.CollectionCount)
	}
	if len(stats.Collections) != 2 {
		t.Fatalf("len(Collections) = %d, want 2", len(stats.Collections))
	}
}

func TestStatisticsCanRunWhileCollectionListMutates(t *testing.T) {
	withEmptyCollectionList(t)

	done := make(chan struct{})
	errCh := make(chan error, 2)

	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			VqliteCollectionList.Add(&Collection{Name: fmt.Sprintf("c-%d", i), Dim: 3})
			if i%2 == 0 {
				VqliteCollectionList.Delete(fmt.Sprintf("c-%d", i/2))
			}
		}
	}()

	go func() {
		for {
			select {
			case <-done:
				errCh <- nil
				return
			default:
				_ = Statistics()
			}
		}
	}()

	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestSegmentAddDocumentDoesNotWriteMetadataWhenIndexUnavailable(t *testing.T) {
	seg := &Segment{
		SegmentConfig:   SegmentConfig{Dim: 2},
		SegmentMetadata: NewSegmentMetadata(),
	}

	err := seg.AddDocument(&AddDocumentRequest{
		Vqid:     "doc-1",
		Metadata: map[string]interface{}{"title": "first"},
		Vectors:  [][]float32{{1, 2}},
	})
	assertErrorKind(t, err, vqlerrors.Unavailable)

	if got := seg.SegmentMetadata.Size(); got != 0 {
		t.Fatalf("metadata size = %d, want 0", got)
	}
	if seg.Dirty.Load() {
		t.Fatal("segment should not be dirty after failed add")
	}
}

func TestSegmentBatchAddDocumentsDoesNotWriteMetadataWhenIndexUnavailable(t *testing.T) {
	seg := &Segment{
		SegmentConfig:   SegmentConfig{Dim: 2},
		SegmentMetadata: NewSegmentMetadata(),
	}

	err := seg.BatchAddDocuments(&BatchAddDocumentsRequest{
		Documents: []AddDocumentRequest{
			{
				Vqid:     "doc-1",
				Metadata: map[string]interface{}{"title": "first"},
				Vectors:  [][]float32{{1, 2}},
			},
			{
				Vqid:     "doc-2",
				Metadata: map[string]interface{}{"title": "second"},
				Vectors:  [][]float32{{3, 4}},
			},
		},
	})
	assertErrorKind(t, err, vqlerrors.Unavailable)

	if got := seg.SegmentMetadata.Size(); got != 0 {
		t.Fatalf("metadata size = %d, want 0", got)
	}
	if seg.Dirty.Load() {
		t.Fatal("segment should not be dirty after failed batch add")
	}
}

func TestCollectionMetadataOperations(t *testing.T) {
	seg := &Segment{
		SegmentConfig:   SegmentConfig{SegmentId: 2},
		SegmentMetadata: NewSegmentMetadata(),
	}
	seg.SegmentMetadata.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"first"}`)})
	seg.SegmentMetadata.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"duplicate"}`)})
	seg.SegmentMetadata.Add(&Metadata{Vqid: "doc-2", Data: []byte(`{"title":"other"}`)})

	col := &Collection{Name: "docs", Dim: 3, Segments: []*Segment{seg}}

	one := col.GetDocumentMetadata("doc-1", false)
	if len(one) != 1 || one[0].SegmentId != 2 {
		t.Fatalf("GetDocumentMetadata one = %#v", one)
	}
	all := col.GetDocumentMetadata("doc-1", true)
	if len(all) != 2 {
		t.Fatalf("GetDocumentMetadata all len = %d, want 2", len(all))
	}

	updated := col.UpdateDocumentMetadata(&UpdateDocumentMetadataRequest{
		Vqid:     "doc-1",
		Metadata: map[string]interface{}{"title": "updated"},
	})
	if updated != 2 {
		t.Fatalf("UpdateDocumentMetadata() = %d, want 2", updated)
	}
	if !seg.Dirty.Load() {
		t.Fatal("segment should be dirty after update")
	}

	seg.Dirty.Store(false)
	deleted := col.DeleteDocument("doc-2")
	if deleted != 1 {
		t.Fatalf("DeleteDocument() = %d, want 1", deleted)
	}
	if !seg.Dirty.Load() {
		t.Fatal("segment should be dirty after delete")
	}
}

func TestCollectionSegmentHelpers(t *testing.T) {
	seg0 := &Segment{SegmentConfig: SegmentConfig{SegmentId: 0}}
	seg1 := &Segment{SegmentConfig: SegmentConfig{SegmentId: 1}}
	col := &Collection{Name: "docs", Dim: 3, Segments: []*Segment{seg0, seg1}}

	if got := col.DimValue(); got != 3 {
		t.Fatalf("DimValue() = %d, want 3", got)
	}
	if got := col.GetSegmentBySegmentId(1); got != seg1 {
		t.Fatalf("GetSegmentBySegmentId(1) = %#v, want seg1", got)
	}
	if got := col.GetSegmentBySegmentId(99); got != nil {
		t.Fatalf("GetSegmentBySegmentId(99) = %#v, want nil", got)
	}
	if got := col.GetSearchableSegments(); len(got) != 0 {
		t.Fatalf("GetSearchableSegments() = %#v, want empty for nil indexes", got)
	}

	col = &Collection{Name: "sparse", Segments: []*Segment{{SegmentConfig: SegmentConfig{SegmentId: 3}}, {SegmentConfig: SegmentConfig{SegmentId: 9}}}}
	if got := col.GetSegmentBySegmentId(3); got != col.Segments[0] {
		t.Fatalf("sparse GetSegmentBySegmentId(3) = %#v", got)
	}
}

func TestCheckSearchOptDefaults(t *testing.T) {
	t.Setenv("VQINDEX_RERANK", "")
	opt := QueryOpt{}
	CheckSearchOpt(&opt)
	if opt.TopK != 30 || opt.Timeout != 60 || opt.NProbe != 128 || opt.Reorder != 128 {
		t.Fatalf("defaults = %#v", opt)
	}
	if opt.Rerank == nil || *opt.Rerank != RerankFull || opt.RerankMode() != RerankFull {
		t.Fatalf("default rerank = %#v (mode=%d), want %d (RerankFull)", opt.Rerank, opt.RerankMode(), RerankFull)
	}

	// Explicit rerank modes 0 (off) and 1 (single) must not be overwritten by CheckSearchOpt
	for _, explicit := range []int{RerankOff, RerankSingle, RerankFull} {
		o := QueryOpt{Rerank: IntPtr(explicit)}
		CheckSearchOpt(&o)
		if o.Rerank == nil || *o.Rerank != explicit || o.RerankMode() != explicit {
			t.Fatalf("explicit rerank %d overwritten to %#v", explicit, o.Rerank)
		}
		if err := ValidateSearchOpt(o); err != nil {
			t.Fatalf("ValidateSearchOpt(%d) unexpected error = %v", explicit, err)
		}
	}

	assertErrorKind(t, ValidateSearchOpt(QueryOpt{Rerank: IntPtr(-1)}), vqlerrors.InvalidArgument)
	assertErrorKind(t, ValidateSearchOpt(QueryOpt{Rerank: IntPtr(3)}), vqlerrors.InvalidArgument)
}
