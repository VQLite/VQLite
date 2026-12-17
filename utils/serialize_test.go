package utils

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestDumpAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payload.gob")
	input := map[string]interface{}{
		"name": "doc",
		"tags": []interface{}{"a", "b"},
	}

	if err := Dump(input, path); err != nil {
		t.Fatalf("Dump() error = %v", err)
	}

	var output map[string]interface{}
	if err := Load(&output, path); err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if !reflect.DeepEqual(output, input) {
		t.Fatalf("Load() = %#v, want %#v", output, input)
	}
}

func TestLoadMissingFileReturnsError(t *testing.T) {
	var output map[string]interface{}
	if err := Load(&output, filepath.Join(t.TempDir(), "missing.gob")); err == nil {
		t.Fatal("expected error for missing file")
	}
}
