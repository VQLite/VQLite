package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"vqlite/config"
	"vqlite/core"

	"github.com/gin-gonic/gin"
)

func performJSONRequest(handler gin.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
	return performJSONRequestWithRoute(handler, method, target, target, body)
}

func performJSONRequestWithRoute(handler gin.HandlerFunc, method, route, target, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, route, handler)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, req)
	return recorder
}

func TestGetHealth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/ping", GetHealth)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("status body = %v, want ok", body["status"])
	}
}

func TestBatchAddDocumentsRejectsEmptyDocumentsBeforeCoreLookup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/collections/:target/documents", BatchAddDocuments)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/collections/missing/documents", strings.NewReader(`{"documents":[]}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	var body struct {
		Status string `json:"status"`
		Error  struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body.Error.Code != "invalid_argument" || body.Error.Message != "documents is empty" {
		t.Fatalf("error body = %#v", body.Error)
	}
}

func TestUpdateConfigUpdatesSegmentVectorMaxSize(t *testing.T) {
	oldConfig := config.GlobalConfig
	config.GlobalConfig = &config.Config{ServiceConfig: config.ServiceConfig{SegmentVectorMaxSize: 10000}}
	t.Cleanup(func() {
		config.GlobalConfig = oldConfig
	})

	recorder := performJSONRequest(UpdateConfig, http.MethodPost, "/config", `{"segment_vector_max_size":12345}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := config.GlobalConfig.ServiceConfig.SegmentVectorMaxSize; got != 12345 {
		t.Fatalf("SegmentVectorMaxSize = %d, want 12345", got)
	}
}

func TestCreateCollectionBadJSONUsesStandardError(t *testing.T) {
	recorder := performJSONRequest(CreateCollection, http.MethodPost, "/collections", `{bad-json`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	var body struct {
		Status string `json:"status"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body.Status != "error" || body.Error.Code != "invalid_argument" {
		t.Fatalf("body = %#v", body)
	}
}

func TestVQLiteStatisticsHandler(t *testing.T) {
	oldCollections := core.VqliteCollectionList.Collections
	core.VqliteCollectionList.Collections = make(map[string]*core.Collection)
	t.Cleanup(func() { core.VqliteCollectionList.Collections = oldCollections })

	recorder := performJSONRequest(VQLiteStatistics, http.MethodGet, "/statistics", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("body status = %v, want ok", body["status"])
	}
}

func TestCollectionHandlersReturnStandardErrorsForMissingCollection(t *testing.T) {
	oldConfig := config.GlobalConfig
	oldCollections := core.VqliteCollectionList.Collections
	config.GlobalConfig = &config.Config{ServiceConfig: config.ServiceConfig{DataPath: t.TempDir()}}
	core.VqliteCollectionList.Collections = make(map[string]*core.Collection)
	t.Cleanup(func() {
		config.GlobalConfig = oldConfig
		core.VqliteCollectionList.Collections = oldCollections
	})

	tests := []struct {
		name   string
		method string
		route  string
		target string
		body   string
		fn     gin.HandlerFunc
		want   int
		code   string
	}{
		{name: "drop", method: http.MethodDelete, route: "/collection/:target", target: "/collection/missing", body: `{}`, fn: DropCollection, want: http.StatusNotFound, code: "not_found"},
		{name: "search", method: http.MethodPost, route: "/collection/:target/search", target: "/collection/missing/search", body: `{"vectors":[[1,2]]}`, fn: SearchCollection, want: http.StatusNotFound, code: "not_found"},
		{name: "train", method: http.MethodPost, route: "/collection/:target/train", target: "/collection/missing/train", body: `{}`, fn: TrainCollection, want: http.StatusNotFound, code: "not_found"},
		{name: "dump", method: http.MethodPost, route: "/collection/:target/dump", target: "/collection/missing/dump", body: `{}`, fn: DumpCollection, want: http.StatusNotFound, code: "not_found"},
		{name: "dump metadata", method: http.MethodPost, route: "/collection/:target/dump/metadata", target: "/collection/missing/dump/metadata", body: `{}`, fn: DumpCollectionMetadata, want: http.StatusNotFound, code: "not_found"},
		{name: "dump index", method: http.MethodPost, route: "/collection/:target/dump/index", target: "/collection/missing/dump/index", body: `{}`, fn: DumpCollectionIndex, want: http.StatusNotFound, code: "not_found"},
		{name: "detach", method: http.MethodPost, route: "/collection/:target/detach", target: "/collection/missing/detach", body: `{}`, fn: DetachCollection, want: http.StatusNotFound, code: "not_found"},
		{name: "add doc", method: http.MethodPost, route: "/collection/:target/document", target: "/collection/missing/document", body: `{"vqid":"doc","vectors":[[1,2]]}`, fn: AddDocument, want: http.StatusNotFound, code: "not_found"},
		{name: "delete doc", method: http.MethodDelete, route: "/collection/:target/document", target: "/collection/missing/document", body: `{"vqid":"doc"}`, fn: DeleteDocument, want: http.StatusNotFound, code: "not_found"},
		{name: "update doc", method: http.MethodPut, route: "/collection/:target/document", target: "/collection/missing/document", body: `{"vqid":"doc","metadata":{"a":1}}`, fn: UpdateDocumentMetadata, want: http.StatusNotFound, code: "not_found"},
		{name: "get doc", method: http.MethodGet, route: "/collection/:target/document", target: "/collection/missing/document?vqid=doc&all=true", body: ``, fn: GetDocumentMetadata, want: http.StatusNotFound, code: "not_found"},
		{name: "multi search validation", method: http.MethodPost, route: "/collection/search", target: "/collection/search", body: `{"vectors":[[1,2]],"collections":[]}`, fn: SearchMultipleCollections, want: http.StatusBadRequest, code: "invalid_argument"},
		{name: "search invalid rerank json", method: http.MethodPost, route: "/collection/:target/search", target: "/collection/missing/search", body: `{"vectors":[[1,2]],"opt":{"rerank":9}}`, fn: SearchCollection, want: http.StatusBadRequest, code: "invalid_argument"},
		{name: "search invalid rerank query", method: http.MethodPost, route: "/collection/:target/search", target: "/collection/missing/search?rerank=abc", body: `{"vectors":[[1,2]]}`, fn: SearchCollection, want: http.StatusBadRequest, code: "invalid_argument"},
		{name: "multi search invalid rerank", method: http.MethodPost, route: "/collection/search", target: "/collection/search", body: `{"vectors":[[1,2]],"collections":["a"],"opt":{"rerank":-1}}`, fn: SearchMultipleCollections, want: http.StatusBadRequest, code: "invalid_argument"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := performJSONRequestWithRoute(tt.fn, tt.method, tt.route, tt.target, tt.body)
			if recorder.Code != tt.want {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, tt.want, recorder.Body.String())
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v", err)
			}
			if body.Error.Code != tt.code {
				t.Fatalf("error code = %q, want %q", body.Error.Code, tt.code)
			}
		})
	}
}
