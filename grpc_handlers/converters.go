package grpc_handlers

import (
	"vqlite/core"
	scann "vqlite/engine/go-scann"
	"vqlite/pb"

	"google.golang.org/protobuf/types/known/structpb"
)

// --- Primitive Converters ---

func pbToCoreQueryOptions(opt *pb.QueryOptions) core.QueryOpt {
	if opt == nil {
		return core.QueryOpt{}
	}
	var rerank *int
	if opt.Rerank != nil {
		v := int(opt.GetRerank())
		rerank = &v
	}
	return core.QueryOpt{
		TopK:    int(opt.GetTopK()),
		NProbe:  int(opt.GetNProbe()),
		Reorder: int(opt.GetReorder()),
		Timeout: int(opt.GetTimeout()),
		Rerank:  rerank,
	}
}

func pbToCoreVectors(pbVectors []*pb.Vector) [][]float32 {
	if pbVectors == nil {
		return nil
	}
	vectors := make([][]float32, len(pbVectors))
	for i, v := range pbVectors {
		vectors[i] = v.GetValues()
	}
	return vectors
}

func coreToPbSearchResults(results [][]core.SearchResult) ([]*pb.SearchResultList, error) {
	if results == nil {
		return nil, nil
	}
	pbResults := make([]*pb.SearchResultList, 0, len(results))

	// 遍历二维切片
	for _, resList := range results {
		listItems := make([]*pb.SearchResultItem, 0, len(resList))
		for _, res := range resList {
			metadata, err := structpb.NewStruct(res.Metadata)
			if err != nil {
				return nil, err
			}
			listItems = append(listItems, &pb.SearchResultItem{
				Vqid:     res.Vqid,
				Score:    res.Score,
				Metadata: metadata,
				Tag:      res.Tag,
			})
		}
		pbResults = append(pbResults, &pb.SearchResultList{
			Items: listItems,
		})
	}
	return pbResults, nil
}

// --- Document Converters ---

func pbToCoreDocument(doc *pb.Document) core.AddDocumentRequest {
	if doc == nil {
		return core.AddDocumentRequest{}
	}
	var metadata map[string]interface{}
	if doc.GetMetadata() != nil {
		metadata = doc.GetMetadata().AsMap()
	}
	return core.AddDocumentRequest{
		Vqid:       doc.GetVqid(),
		Metadata:   metadata,
		Vectors:    pbToCoreVectors(doc.GetVectors()),
		VectorsTag: doc.GetVectorsTag(),
	}
}

func pbToCoreBatchDocumentsRequest(req *pb.BatchAddDocumentsRequest) *core.BatchAddDocumentsRequest {
	if req == nil {
		return nil
	}
	coreDocs := make([]core.AddDocumentRequest, len(req.GetDocuments()))
	for i, doc := range req.GetDocuments() {
		coreDocs[i] = pbToCoreDocument(doc)
	}
	return &core.BatchAddDocumentsRequest{
		Documents: coreDocs,
	}
}

func coreToPbDocumentMetadataResults(results []core.DocumentMetadataResult) ([]*pb.DocumentMetadataResult, error) {
	if results == nil {
		return nil, nil
	}
	pbResults := make([]*pb.DocumentMetadataResult, len(results))
	for i, res := range results {
		dataValue, err := structpb.NewValue(res.Data)
		if err != nil {
			return nil, err
		}
		pbResults[i] = &pb.DocumentMetadataResult{
			Vqid:      res.Vqid,
			Data:      dataValue,
			SegmentId: res.SegmentId,
		}
	}
	return pbResults, nil
}

// --- Statistics Converters ---

func coreToPbIndexStatistics(stats scann.IndexStatistics) *pb.IndexStatistics {
	return &pb.IndexStatistics{
		DatasetSize:    stats.DatasetSize,
		VidSize:        stats.VidSize,
		IndexSize:      stats.IndexSize,
		Nlist:          stats.Nlist,
		VecDim:         stats.VecDim,
		BruteThreshold: stats.BruteThreshold,
		IsBrute:        stats.IsBrute,
		Status:         stats.Status,
		TrainedAt:      stats.TrainedAt,
	}
}

func coreToPbSegmentStatistics(stats core.SegmentStatistics) *pb.SegmentStatistics {
	return &pb.SegmentStatistics{
		SegmentId:       stats.SegmentId,
		Dim:             int32(stats.Dim),
		IndexStatistics: coreToPbIndexStatistics(stats.IndexStatistics),
		VectorCount:     stats.VectorCount,
		DocCount:        stats.DocCount,
	}
}

func coreToPbCollectionStatistics(stats *core.CollectionStatistics) *pb.CollectionStatistics {
	if stats == nil {
		return nil
	}
	segments := make([]*pb.SegmentStatistics, len(stats.Segments))
	for i, seg := range stats.Segments {
		segments[i] = coreToPbSegmentStatistics(seg)
	}
	return &pb.CollectionStatistics{
		CollectionName: stats.CollectionName,
		Segments:       segments,
		SegmentCount:   stats.SegmentCount,
		TotalIndexSize: stats.TotalIndexSize,
		VectorCount:    stats.VectorCount,
		DocCount:       stats.DocCount,
	}
}

func coreToPbVQLiteStatistics(stats *core.VQLiteStatistics) *pb.VQLiteStatistics {
	if stats == nil {
		return nil
	}
	collections := make([]*pb.CollectionStatistics, len(stats.Collections))
	for i := range stats.Collections {
		collections[i] = coreToPbCollectionStatistics(&stats.Collections[i])
	}
	return &pb.VQLiteStatistics{
		Collections:     collections,
		CollectionCount: stats.CollectionCount,
		TotalIndexSize:  stats.TotalIndexSize,
		TotalDocCount:   stats.DocCount,
	}
}
