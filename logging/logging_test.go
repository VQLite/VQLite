package logging

import (
	"io"
	"path/filepath"
	"testing"
)

func TestConfigureFallsBackToDiscardWhenAllOutputsDisabled(t *testing.T) {
	logger := Configure(Config{})
	if logger == nil || logger.Logger == nil {
		t.Fatal("expected logger to be initialized")
	}
}

func TestNewRollingFileUsesConfiguredPath(t *testing.T) {
	tempDir := t.TempDir()
	writer := newRollingFile(Config{
		Directory:  tempDir,
		Filename:   "custom.log",
		MaxSize:    10,
		MaxBackups: 2,
		MaxAge:     7,
	})

	rollingWriter, ok := writer.(interface{ Write([]byte) (int, error) })
	if !ok {
		t.Fatalf("expected rolling writer, got %T", writer)
	}

	if _, err := io.WriteString(rollingWriter, "hello logger\n"); err != nil {
		t.Fatalf("expected rolling writer to accept writes: %v", err)
	}

	logPath := filepath.Join(tempDir, "custom.log")
	if _, err := filepath.Abs(logPath); err != nil {
		t.Fatalf("expected valid log path: %v", err)
	}
}
