package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"vqlite/config"
	"vqlite/core"
)

func TestInitRouterRegistersCoreRoutes(t *testing.T) {
	oldConfig := config.GlobalConfig
	oldCollections := core.VqliteCollectionList.Collections
	config.GlobalConfig = &config.Config{
		ServiceConfig: config.ServiceConfig{
			RunMode:  "release",
			DataPath: t.TempDir(),
		},
	}
	core.VqliteCollectionList.Collections = make(map[string]*core.Collection)
	t.Cleanup(func() {
		config.GlobalConfig = oldConfig
		core.VqliteCollectionList.Collections = oldCollections
	})

	router := InitRouter()

	ping := httptest.NewRecorder()
	router.ServeHTTP(ping, httptest.NewRequest(http.MethodGet, "/api/ping", nil))
	if ping.Code != http.StatusOK {
		t.Fatalf("/api/ping status = %d, want 200", ping.Code)
	}

	metrics := httptest.NewRecorder()
	router.ServeHTTP(metrics, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if metrics.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d, want 200", metrics.Code)
	}
	if !strings.Contains(metrics.Body.String(), "vqlite_cgo_pool_capacity") {
		t.Fatal("/metrics does not include cgo pool metrics")
	}
}
