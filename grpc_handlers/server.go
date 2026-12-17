package grpc_handlers

import (
	"context"
	"fmt"
	"strings"
	"vqlite/config"
	"vqlite/core"
	"vqlite/pb"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	// FIX 1: "google.golang.org/protobuf/types/known/structpb" 已经被移除
)

// VQLiteGrpcServer 实现了 pb.VQLiteServiceServer 接口
type VQLiteGrpcServer struct {
	pb.UnimplementedVQLiteServiceServer
}

// NewVQLiteGrpcServer 创建一个新的 gRPC 服务实例
func NewVQLiteGrpcServer() *VQLiteGrpcServer {
	return &VQLiteGrpcServer{}
}

// Ping --- 系统接口实现 ---
func (s *VQLiteGrpcServer) Ping(_ context.Context, _ *emptypb.Empty) (*pb.PingResponse, error) {
	return &pb.PingResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) GetStatistics(_ context.Context, _ *emptypb.Empty) (*pb.VQLiteStatisticsResponse, error) {
	stats := core.Statistics()
	pbStats := coreToPbVQLiteStatistics(stats)
	return &pb.VQLiteStatisticsResponse{Status: "ok", Data: pbStats}, nil
}

// CreateCollection --- 集合管理接口实现 ---
func (s *VQLiteGrpcServer) CreateCollection(_ context.Context, req *pb.CreateCollectionRequest) (*pb.CollectionStatisticsResponse, error) {
	col, err := core.CreateCollection(req.GetName(), int(req.GetDim()))
	if err != nil {
		return nil, grpcError("failed to create collection", err)
	}
	stats := col.Statistics() // stats 是 *core.CollectionStatistics 类型
	return &pb.CollectionStatisticsResponse{Status: "ok", Data: coreToPbCollectionStatistics(stats)}, nil
}

func (s *VQLiteGrpcServer) DropCollection(_ context.Context, req *pb.DropCollectionRequest) (*pb.StatusResponse, error) {
	if err := core.DropCollection(req.GetCollectionName()); err != nil {
		return nil, grpcError("failed to drop collection", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) TrainCollection(_ context.Context, req *pb.TrainCollectionRequest) (*pb.StatusResponse, error) {
	err := core.TrainCollection(req.GetCollectionName(), int(req.GetThreads()), req.GetIgnoreCheck())
	if err != nil {
		return nil, grpcError("failed to train collection", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) LoadCollection(_ context.Context, req *pb.LoadCollectionRequest) (*pb.StatusResponse, error) {
	err := core.LoadCollection(req.GetCollectionName())
	if err != nil {
		return nil, grpcError("failed to load collection", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) DetachCollection(_ context.Context, req *pb.DetachCollectionRequest) (*pb.StatusResponse, error) {
	err := core.DetachCollection(req.GetCollectionName())
	if err != nil {
		return nil, grpcError("failed to detach collection", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

// DumpCollection --- 数据导出接口实现 ---
func (s *VQLiteGrpcServer) DumpCollection(_ context.Context, req *pb.DumpCollectionRequest) (*pb.StatusResponse, error) {
	err := core.DumpCollection(req.GetCollectionName())
	if err != nil {
		return nil, grpcError("failed to dump collection", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) DumpCollectionMetadata(_ context.Context, req *pb.DumpCollectionMetadataRequest) (*pb.StatusResponse, error) {
	err := core.DumpCollectionMetadata(req.GetCollectionName())
	if err != nil {
		return nil, grpcError("failed to dump collection metadata", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) DumpCollectionIndex(_ context.Context, req *pb.DumpCollectionIndexRequest) (*pb.StatusResponse, error) {
	err := core.DumpCollectionIndex(req.GetCollectionName())
	if err != nil {
		return nil, grpcError("failed to dump collection index", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

// Search --- 搜索接口实现 ---
func (s *VQLiteGrpcServer) Search(_ context.Context, req *pb.SearchRequest) (*pb.SearchResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "search request is nil")
	}
	vectors := pbToCoreVectors(req.GetVectors())
	if err := validateSearchRequest(req.GetCollectionName(), vectors); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	opt := pbToCoreQueryOptions(req.GetOpt())

	result, err := core.SearchCollection(req.GetCollectionName(), vectors, opt)
	if err != nil {
		return nil, grpcError("search failed", err)
	}

	pbResults, err := coreToPbSearchResults(result)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to convert search results: %v", err)
	}

	return &pb.SearchResponse{Status: "ok", Data: pbResults}, nil
}

func (s *VQLiteGrpcServer) SearchMultipleCollections(_ context.Context, req *pb.SearchMultipleCollectionsRequest) (*pb.SearchResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "search request is nil")
	}
	vectors := pbToCoreVectors(req.GetVectors())
	if err := validateMultiCollectionSearchRequest(req.GetCollectionNames(), vectors); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	opt := pbToCoreQueryOptions(req.GetOpt())

	result, err := core.SearchMultipleCollections(req.GetCollectionNames(), vectors, opt)
	if err != nil {
		return nil, grpcError("multi-collection search failed", err)
	}

	pbResults, err := coreToPbSearchResults(result)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to convert search results: %v", err)
	}

	return &pb.SearchResponse{Status: "ok", Data: pbResults}, nil
}

// AddDocument --- 文档管理接口实现 ---
func (s *VQLiteGrpcServer) AddDocument(_ context.Context, req *pb.AddDocumentRequest) (*pb.StatusResponse, error) {
	doc := pbToCoreDocument(req.GetDocument())
	err := core.AddDocument(req.GetCollectionName(), &doc)
	if err != nil {
		return nil, grpcError("failed to add document", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) BatchAddDocuments(_ context.Context, req *pb.BatchAddDocumentsRequest) (*pb.StatusResponse, error) {
	docs := pbToCoreBatchDocumentsRequest(req)
	err := core.BatchAddDocuments(req.GetCollectionName(), docs)
	if err != nil {
		return nil, grpcError("failed to batch add documents", err)
	}
	return &pb.StatusResponse{Status: "ok"}, nil
}

func (s *VQLiteGrpcServer) DeleteDocument(_ context.Context, req *pb.DeleteDocumentRequest) (*pb.CountResponse, error) {
	count, err := core.DeleteDocument(req.GetCollectionName(), req.GetVqid())
	if err != nil {
		return nil, grpcError("failed to delete document", err)
	}
	// FIX 5: 显式将 int 转换为 int64
	return &pb.CountResponse{Status: "ok", Count: int64(count)}, nil
}

func (s *VQLiteGrpcServer) UpdateDocumentMetadata(_ context.Context, req *pb.UpdateDocumentMetadataRequest) (*pb.CountResponse, error) {
	var metadata map[string]interface{}
	if req.GetMetadata() != nil {
		metadata = req.GetMetadata().AsMap()
	}

	coreReq := &core.UpdateDocumentMetadataRequest{
		Vqid:     req.GetVqid(),
		Metadata: metadata,
	}

	count, err := core.UpdateDocumentMetadata(req.GetCollectionName(), coreReq)
	if err != nil {
		return nil, grpcError("failed to update document metadata", err)
	}
	// FIX 6: 显式将 int 转换为 int64
	return &pb.CountResponse{Status: "ok", Count: int64(count)}, nil
}

func (s *VQLiteGrpcServer) GetDocumentMetadata(_ context.Context, req *pb.GetDocumentMetadataRequest) (*pb.GetDocumentMetadataResponse, error) {
	results, err := core.GetDocumentMetadata(req.GetCollectionName(), req.GetVqid(), req.GetAll())
	if err != nil {
		return nil, grpcError("failed to get document metadata", err)
	}

	pbResults, err := coreToPbDocumentMetadataResults(results)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to convert metadata results: %v", err)
	}

	return &pb.GetDocumentMetadataResponse{Status: "ok", Data: pbResults}, nil
}

func (s *VQLiteGrpcServer) UpdateConfig(_ context.Context, req *pb.UpdateConfigRequest) (*pb.StatusResponse, error) {
	if req.GetSegmentVectorMaxSize() > 0 {
		config.UpdateSegmentVectorMaxSize(req.GetSegmentVectorMaxSize())
	}
	return &pb.StatusResponse{Status: "ok", Message: "config updated"}, nil
}

func validateSearchRequest(collectionName string, vectors [][]float32) error {
	if strings.TrimSpace(collectionName) == "" {
		return fmt.Errorf("collection_name is required")
	}
	return validateVectors(vectors)
}

func validateVectors(vectors [][]float32) error {
	if len(vectors) == 0 {
		return fmt.Errorf("vectors must not be empty")
	}
	for i, vec := range vectors {
		if len(vec) == 0 {
			return fmt.Errorf("vector %d must not be empty", i)
		}
	}
	return nil
}

func validateMultiCollectionSearchRequest(collectionNames []string, vectors [][]float32) error {
	if len(collectionNames) == 0 {
		return fmt.Errorf("collection_names must not be empty")
	}
	for i, collectionName := range collectionNames {
		if strings.TrimSpace(collectionName) == "" {
			return fmt.Errorf("collection_names[%d] is empty", i)
		}
	}
	return validateVectors(vectors)
}
