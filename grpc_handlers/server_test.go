package grpc_handlers

import (
	"context"
	"testing"
	"vqlite/config"
	"vqlite/core"
	"vqlite/pb"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestPing(t *testing.T) {
	resp, err := NewVQLiteGrpcServer().Ping(context.Background(), nil)
	if err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
	if resp.GetStatus() != "ok" {
		t.Fatalf("status = %q, want ok", resp.GetStatus())
	}
}

func TestGetStatistics(t *testing.T) {
	oldCollections := core.VqliteCollectionList.Collections
	core.VqliteCollectionList.Collections = make(map[string]*core.Collection)
	t.Cleanup(func() { core.VqliteCollectionList.Collections = oldCollections })

	resp, err := NewVQLiteGrpcServer().GetStatistics(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetStatistics() error = %v", err)
	}
	if resp.GetStatus() != "ok" || resp.GetData().GetCollectionCount() != 0 {
		t.Fatalf("response = %#v", resp)
	}
}

func TestCollectionRPCsReturnMappedErrors(t *testing.T) {
	oldConfig := config.GlobalConfig
	oldCollections := core.VqliteCollectionList.Collections
	config.GlobalConfig = &config.Config{ServiceConfig: config.ServiceConfig{DataPath: t.TempDir()}}
	core.VqliteCollectionList.Collections = make(map[string]*core.Collection)
	t.Cleanup(func() {
		config.GlobalConfig = oldConfig
		core.VqliteCollectionList.Collections = oldCollections
	})

	server := NewVQLiteGrpcServer()
	tests := []struct {
		name string
		fn   func() error
		want codes.Code
	}{
		{name: "create invalid", fn: func() error {
			_, err := server.CreateCollection(context.Background(), &pb.CreateCollectionRequest{Name: "", Dim: 2})
			return err
		}, want: codes.InvalidArgument},
		{name: "drop missing", fn: func() error {
			_, err := server.DropCollection(context.Background(), &pb.DropCollectionRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "train missing", fn: func() error {
			_, err := server.TrainCollection(context.Background(), &pb.TrainCollectionRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "detach missing", fn: func() error {
			_, err := server.DetachCollection(context.Background(), &pb.DetachCollectionRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "dump missing", fn: func() error {
			_, err := server.DumpCollection(context.Background(), &pb.DumpCollectionRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "dump metadata missing", fn: func() error {
			_, err := server.DumpCollectionMetadata(context.Background(), &pb.DumpCollectionMetadataRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "dump index missing", fn: func() error {
			_, err := server.DumpCollectionIndex(context.Background(), &pb.DumpCollectionIndexRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "add document missing", fn: func() error {
			_, err := server.AddDocument(context.Background(), &pb.AddDocumentRequest{CollectionName: "missing", Document: &pb.Document{Vqid: "doc"}})
			return err
		}, want: codes.NotFound},
		{name: "batch add missing", fn: func() error {
			_, err := server.BatchAddDocuments(context.Background(), &pb.BatchAddDocumentsRequest{CollectionName: "missing"})
			return err
		}, want: codes.NotFound},
		{name: "delete missing", fn: func() error {
			_, err := server.DeleteDocument(context.Background(), &pb.DeleteDocumentRequest{CollectionName: "missing", Vqid: "doc"})
			return err
		}, want: codes.NotFound},
		{name: "update missing", fn: func() error {
			_, err := server.UpdateDocumentMetadata(context.Background(), &pb.UpdateDocumentMetadataRequest{CollectionName: "missing", Vqid: "doc"})
			return err
		}, want: codes.NotFound},
		{name: "get metadata missing", fn: func() error {
			_, err := server.GetDocumentMetadata(context.Background(), &pb.GetDocumentMetadataRequest{CollectionName: "missing", Vqid: "doc"})
			return err
		}, want: codes.NotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.fn()
			if status.Code(err) != tt.want {
				t.Fatalf("code = %s, want %s; err=%v", status.Code(err), tt.want, err)
			}
		})
	}
}

func TestUpdateConfigRPC(t *testing.T) {
	oldConfig := config.GlobalConfig
	config.GlobalConfig = &config.Config{ServiceConfig: config.ServiceConfig{SegmentVectorMaxSize: 10000}}
	t.Cleanup(func() { config.GlobalConfig = oldConfig })

	resp, err := NewVQLiteGrpcServer().UpdateConfig(context.Background(), &pb.UpdateConfigRequest{SegmentVectorMaxSize: 12345})
	if err != nil {
		t.Fatalf("UpdateConfig() error = %v", err)
	}
	if resp.GetStatus() != "ok" {
		t.Fatalf("status = %q, want ok", resp.GetStatus())
	}
	if got := config.GlobalConfig.ServiceConfig.SegmentVectorMaxSize; got != 12345 {
		t.Fatalf("SegmentVectorMaxSize = %d, want 12345", got)
	}
}

func TestSearchRejectsInvalidRequestsBeforeCoreLookup(t *testing.T) {
	server := NewVQLiteGrpcServer()

	tests := []struct {
		name string
		req  *pb.SearchRequest
	}{
		{name: "nil", req: nil},
		{name: "missing collection", req: &pb.SearchRequest{Vectors: []*pb.Vector{{Values: []float32{1}}}}},
		{name: "empty vectors", req: &pb.SearchRequest{CollectionName: "docs"}},
		{name: "empty vector", req: &pb.SearchRequest{CollectionName: "docs", Vectors: []*pb.Vector{{}}}},
		{name: "invalid rerank", req: func() *pb.SearchRequest {
			bad := int32(9)
			return &pb.SearchRequest{CollectionName: "docs", Vectors: []*pb.Vector{{Values: []float32{1}}}, Opt: &pb.QueryOptions{Rerank: &bad}}
		}()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := server.Search(context.Background(), tt.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("Search() code = %s, want InvalidArgument; err=%v", status.Code(err), err)
			}
		})
	}
}

func TestSearchMultipleCollectionsRejectsInvalidRequestsBeforeCoreLookup(t *testing.T) {
	server := NewVQLiteGrpcServer()

	tests := []struct {
		name string
		req  *pb.SearchMultipleCollectionsRequest
	}{
		{name: "nil", req: nil},
		{name: "missing collections", req: &pb.SearchMultipleCollectionsRequest{Vectors: []*pb.Vector{{Values: []float32{1}}}}},
		{name: "blank collection", req: &pb.SearchMultipleCollectionsRequest{CollectionNames: []string{"docs", " "}, Vectors: []*pb.Vector{{Values: []float32{1}}}}},
		{name: "empty vectors", req: &pb.SearchMultipleCollectionsRequest{CollectionNames: []string{"docs"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := server.SearchMultipleCollections(context.Background(), tt.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("SearchMultipleCollections() code = %s, want InvalidArgument; err=%v", status.Code(err), err)
			}
		})
	}
}
