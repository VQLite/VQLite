package grpc_handlers

import (
	"reflect"
	"testing"
	"vqlite/core"
	scann "vqlite/engine/go-scann"
	"vqlite/pb"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestCoreToPbVQLiteStatisticsUsesTotalDocCount(t *testing.T) {
	stats := &core.VQLiteStatistics{
		CollectionCount: 2,
		TotalIndexSize:  64,
		DocCount:        9,
	}

	got := coreToPbVQLiteStatistics(stats)
	if got.GetCollectionCount() != 2 {
		t.Fatalf("CollectionCount = %d, want 2", got.GetCollectionCount())
	}
	if got.GetTotalIndexSize() != 64 {
		t.Fatalf("TotalIndexSize = %d, want 64", got.GetTotalIndexSize())
	}
	if got.GetTotalDocCount() != 9 {
		t.Fatalf("TotalDocCount = %d, want 9", got.GetTotalDocCount())
	}
}

func TestCoreToPbDocumentMetadataResultsUsesValueForArbitraryData(t *testing.T) {
	results := []core.DocumentMetadataResult{
		{
			Vqid:      "doc-1",
			SegmentId: 7,
			Data: []interface{}{
				map[string]interface{}{"tag": "a"},
				map[string]interface{}{"tag": "b"},
			},
		},
	}

	got, err := coreToPbDocumentMetadataResults(results)
	if err != nil {
		t.Fatalf("coreToPbDocumentMetadataResults() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(results) = %d, want 1", len(got))
	}
	if got[0].GetData().GetListValue() == nil {
		t.Fatalf("Data should be encoded as google.protobuf.Value list, got %T", got[0].GetData().GetKind())
	}
	if len(got[0].GetData().GetListValue().GetValues()) != 2 {
		t.Fatalf("list length = %d, want 2", len(got[0].GetData().GetListValue().GetValues()))
	}
}

func TestPbToCoreQueryOptions(t *testing.T) {
	if got := pbToCoreQueryOptions(nil); !reflect.DeepEqual(got, core.QueryOpt{}) {
		t.Fatalf("nil options = %#v, want zero value", got)
	}

	got := pbToCoreQueryOptions(&pb.QueryOptions{TopK: 7, NProbe: 8, Reorder: 9, Timeout: 10})
	want := core.QueryOpt{TopK: 7, NProbe: 8, Reorder: 9, Timeout: 10}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("options = %#v, want %#v", got, want)
	}

	r0 := int32(0)
	gotZero := pbToCoreQueryOptions(&pb.QueryOptions{TopK: 7, NProbe: 8, Reorder: 9, Timeout: 10, Rerank: &r0})
	if gotZero.Rerank == nil || *gotZero.Rerank != 0 {
		t.Fatalf("explicit Rerank=0 converted to %#v, want *int(0)", gotZero.Rerank)
	}

	r1 := int32(1)
	gotSingle := pbToCoreQueryOptions(&pb.QueryOptions{TopK: 7, Rerank: &r1})
	if gotSingle.Rerank == nil || *gotSingle.Rerank != 1 {
		t.Fatalf("explicit Rerank=1 converted to %#v, want *int(1)", gotSingle.Rerank)
	}
}

func TestPbToCoreVectors(t *testing.T) {
	if got := pbToCoreVectors(nil); got != nil {
		t.Fatalf("nil vectors = %#v, want nil", got)
	}

	got := pbToCoreVectors([]*pb.Vector{
		{Values: []float32{1, 2}},
		nil,
		{Values: []float32{3, 4}},
	})
	want := [][]float32{{1, 2}, nil, {3, 4}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("vectors = %#v, want %#v", got, want)
	}
}

func TestPbToCoreDocument(t *testing.T) {
	metadata, err := structpb.NewStruct(map[string]interface{}{
		"title": "doc",
		"score": 3.5,
	})
	if err != nil {
		t.Fatalf("NewStruct() error = %v", err)
	}

	got := pbToCoreDocument(&pb.Document{
		Vqid:       "doc-1",
		Metadata:   metadata,
		Vectors:    []*pb.Vector{{Values: []float32{1, 2}}, {Values: []float32{3, 4}}},
		VectorsTag: []int64{11, 12},
	})

	if got.Vqid != "doc-1" {
		t.Fatalf("Vqid = %q, want doc-1", got.Vqid)
	}
	if !reflect.DeepEqual(got.Vectors, [][]float32{{1, 2}, {3, 4}}) {
		t.Fatalf("Vectors = %#v", got.Vectors)
	}
	if !reflect.DeepEqual(got.VectorsTag, []int64{11, 12}) {
		t.Fatalf("VectorsTag = %#v", got.VectorsTag)
	}
	if got.Metadata["title"] != "doc" || got.Metadata["score"] != 3.5 {
		t.Fatalf("Metadata = %#v", got.Metadata)
	}
}

func TestPbToCoreBatchDocumentsRequest(t *testing.T) {
	if got := pbToCoreBatchDocumentsRequest(nil); got != nil {
		t.Fatalf("nil request = %#v, want nil", got)
	}

	got := pbToCoreBatchDocumentsRequest(&pb.BatchAddDocumentsRequest{
		Documents: []*pb.Document{
			{Vqid: "doc-1", Vectors: []*pb.Vector{{Values: []float32{1, 2}}}},
			nil,
		},
	})
	if got == nil {
		t.Fatal("batch request is nil")
	}
	if len(got.Documents) != 2 {
		t.Fatalf("len(Documents) = %d, want 2", len(got.Documents))
	}
	if got.Documents[0].Vqid != "doc-1" {
		t.Fatalf("first Vqid = %q, want doc-1", got.Documents[0].Vqid)
	}
	if !reflect.DeepEqual(got.Documents[1], core.AddDocumentRequest{}) {
		t.Fatalf("nil document converted to %#v, want zero value", got.Documents[1])
	}
}

func TestCoreToPbSearchResults(t *testing.T) {
	if got, err := coreToPbSearchResults(nil); err != nil || got != nil {
		t.Fatalf("nil search results = %#v, %v; want nil, nil", got, err)
	}

	got, err := coreToPbSearchResults([][]core.SearchResult{
		{
			{
				Vqid:     "doc-1",
				Score:    0.92,
				Metadata: map[string]interface{}{"title": "hello"},
				Tag:      42,
			},
		},
	})
	if err != nil {
		t.Fatalf("coreToPbSearchResults() error = %v", err)
	}
	if len(got) != 1 || len(got[0].GetItems()) != 1 {
		t.Fatalf("result shape = %#v", got)
	}
	item := got[0].GetItems()[0]
	if item.GetVqid() != "doc-1" || item.GetTag() != 42 || item.GetMetadata().AsMap()["title"] != "hello" {
		t.Fatalf("item = %#v", item)
	}
}

func TestStatisticsConverters(t *testing.T) {
	coreStats := &core.CollectionStatistics{
		CollectionName: "docs",
		SegmentCount:   1,
		TotalIndexSize: 100,
		VectorCount:    3,
		DocCount:       2,
		Segments: []core.SegmentStatistics{
			{
				SegmentId:   9,
				Dim:         128,
				VectorCount: 3,
				DocCount:    2,
				IndexStatistics: scann.IndexStatistics{
					DatasetSize:    3,
					VidSize:        4,
					IndexSize:      5,
					Nlist:          6,
					VecDim:         128,
					BruteThreshold: 7,
					IsBrute:        true,
					Status:         "ready",
					TrainedAt:      99,
				},
			},
		},
	}

	got := coreToPbCollectionStatistics(coreStats)
	if got.GetCollectionName() != "docs" || got.GetSegmentCount() != 1 || got.GetTotalIndexSize() != 100 {
		t.Fatalf("collection stats = %#v", got)
	}
	seg := got.GetSegments()[0]
	if seg.GetSegmentId() != 9 || seg.GetDim() != 128 || seg.GetVectorCount() != 3 || seg.GetDocCount() != 2 {
		t.Fatalf("segment stats = %#v", seg)
	}
	index := seg.GetIndexStatistics()
	if index.GetDatasetSize() != 3 || index.GetStatus() != "ready" || !index.GetIsBrute() || index.GetTrainedAt() != 99 {
		t.Fatalf("index stats = %#v", index)
	}
}

func TestValidateSearchRequests(t *testing.T) {
	tests := []struct {
		name string
		fn   func() error
	}{
		{name: "missing collection", fn: func() error { return validateSearchRequest(" ", [][]float32{{1}}) }},
		{name: "empty vectors", fn: func() error { return validateVectors(nil) }},
		{name: "empty vector", fn: func() error { return validateVectors([][]float32{{}}) }},
		{name: "missing collection names", fn: func() error { return validateMultiCollectionSearchRequest(nil, [][]float32{{1}}) }},
		{name: "blank collection name", fn: func() error { return validateMultiCollectionSearchRequest([]string{"a", " "}, [][]float32{{1}}) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.fn(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}

	if err := validateSearchRequest("docs", [][]float32{{1, 2}}); err != nil {
		t.Fatalf("valid search request error = %v", err)
	}
	if err := validateMultiCollectionSearchRequest([]string{"a", "b"}, [][]float32{{1, 2}}); err != nil {
		t.Fatalf("valid multi-collection search request error = %v", err)
	}
}
