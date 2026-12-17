package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeConfigDefaultsGrpcPortToHTTPPortPlusOne(t *testing.T) {
	cfg := Config{
		ServiceConfig: ServiceConfig{
			Port:     9000,
			GrpcPort: 0,
		},
	}

	normalizeConfig(&cfg)

	if cfg.ServiceConfig.GrpcPort != 9001 {
		t.Fatalf("GrpcPort = %d, want 9001", cfg.ServiceConfig.GrpcPort)
	}
}

func TestNormalizeConfigKeepsExplicitGrpcPort(t *testing.T) {
	cfg := Config{
		ServiceConfig: ServiceConfig{
			Port:     9000,
			GrpcPort: 19000,
		},
	}

	normalizeConfig(&cfg)

	if cfg.ServiceConfig.GrpcPort != 19000 {
		t.Fatalf("GrpcPort = %d, want 19000", cfg.ServiceConfig.GrpcPort)
	}
}

func TestNormalizeConfigKeepsCGOPoolDefaults(t *testing.T) {
	cfg := Config{}

	normalizeConfig(&cfg)

	if cfg.ServiceConfig.CGOSearchPoolSize != 0 {
		t.Fatalf("CGOSearchPoolSize = %d, want 0", cfg.ServiceConfig.CGOSearchPoolSize)
	}
	if cfg.ServiceConfig.CGODynamicPoolSize != 0 {
		t.Fatalf("CGODynamicPoolSize = %d, want 0", cfg.ServiceConfig.CGODynamicPoolSize)
	}
}

func TestNormalizeConfigClampsNegativeCGOPoolSizes(t *testing.T) {
	cfg := Config{
		ServiceConfig: ServiceConfig{
			CGOSearchPoolSize:  -1,
			CGODynamicPoolSize: -2,
		},
	}

	normalizeConfig(&cfg)

	if cfg.ServiceConfig.CGOSearchPoolSize != 0 {
		t.Fatalf("CGOSearchPoolSize = %d, want 0", cfg.ServiceConfig.CGOSearchPoolSize)
	}
	if cfg.ServiceConfig.CGODynamicPoolSize != 0 {
		t.Fatalf("CGODynamicPoolSize = %d, want 0", cfg.ServiceConfig.CGODynamicPoolSize)
	}
}

func TestLoadUsesDefaultsWhenConfigFileIsMissing(t *testing.T) {
	withWorkingDirectory(t, t.TempDir(), func() {
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}

		if cfg.ServiceConfig.Port != 8880 {
			t.Fatalf("Port = %d, want 8880", cfg.ServiceConfig.Port)
		}
		if cfg.ServiceConfig.GrpcPort != 8881 {
			t.Fatalf("GrpcPort = %d, want 8881", cfg.ServiceConfig.GrpcPort)
		}
		if cfg.ServiceConfig.CGOSearchPoolSize != 0 {
			t.Fatalf("CGOSearchPoolSize = %d, want 0", cfg.ServiceConfig.CGOSearchPoolSize)
		}
		if cfg.ServiceConfig.CGODynamicPoolSize != 0 {
			t.Fatalf("CGODynamicPoolSize = %d, want 0", cfg.ServiceConfig.CGODynamicPoolSize)
		}
	})
}

func TestLoadUsesConfiguredGrpcPort(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "vqlite.yaml")
	if err := os.WriteFile(configPath, []byte(`serviceConfig:
  port: 9000
  grpcPort: 19000
  cgoSearchPoolSize: 3
  cgoDynamicPoolSize: 5
`), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	withWorkingDirectory(t, tempDir, func() {
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() returned error: %v", err)
		}

		if cfg.ServiceConfig.Port != 9000 {
			t.Fatalf("Port = %d, want 9000", cfg.ServiceConfig.Port)
		}
		if cfg.ServiceConfig.GrpcPort != 19000 {
			t.Fatalf("GrpcPort = %d, want 19000", cfg.ServiceConfig.GrpcPort)
		}
		if cfg.ServiceConfig.CGOSearchPoolSize != 3 {
			t.Fatalf("CGOSearchPoolSize = %d, want 3", cfg.ServiceConfig.CGOSearchPoolSize)
		}
		if cfg.ServiceConfig.CGODynamicPoolSize != 5 {
			t.Fatalf("CGODynamicPoolSize = %d, want 5", cfg.ServiceConfig.CGODynamicPoolSize)
		}
	})
}

func TestGetSegmentLoadConcurrency(t *testing.T) {
	oldConfig := GlobalConfig
	t.Cleanup(func() { GlobalConfig = oldConfig })

	GlobalConfig = nil
	if got := GetSegmentLoadConcurrency(); got != 4 {
		t.Fatalf("nil config concurrency = %d, want 4", got)
	}

	GlobalConfig = &Config{ServiceConfig: ServiceConfig{SegmentLoadConcurrency: 8}}
	if got := GetSegmentLoadConcurrency(); got != 8 {
		t.Fatalf("configured concurrency = %d, want 8", got)
	}

	GlobalConfig.ServiceConfig.SegmentLoadConcurrency = 0
	if got := GetSegmentLoadConcurrency(); got != 4 {
		t.Fatalf("invalid concurrency = %d, want 4", got)
	}
}

func TestUpdateSegmentVectorMaxSize(t *testing.T) {
	oldConfig := GlobalConfig
	t.Cleanup(func() { GlobalConfig = oldConfig })
	GlobalConfig = &Config{ServiceConfig: ServiceConfig{SegmentVectorMaxSize: 10000}}

	UpdateSegmentVectorMaxSize(12345)
	if got := GlobalConfig.ServiceConfig.SegmentVectorMaxSize; got != 12345 {
		t.Fatalf("SegmentVectorMaxSize = %d, want 12345", got)
	}

	UpdateSegmentVectorMaxSize(1)
	if got := GlobalConfig.ServiceConfig.SegmentVectorMaxSize; got != 10000 {
		t.Fatalf("small SegmentVectorMaxSize = %d, want 10000", got)
	}
}

func withWorkingDirectory(t *testing.T, dir string, fn func()) {
	t.Helper()

	previous, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("change working directory: %v", err)
	}
	defer func() {
		if err := os.Chdir(previous); err != nil {
			t.Fatalf("restore working directory: %v", err)
		}
	}()

	fn()
}
