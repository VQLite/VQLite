package utils

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFileHelpers(t *testing.T) {
	tempDir := t.TempDir()
	nested := filepath.Join(tempDir, "a", "b")
	if err := CreateDirPath(nested); err != nil {
		t.Fatalf("CreateDirPath() error = %v", err)
	}
	if !Exists(nested) {
		t.Fatalf("expected %s to exist", nested)
	}
	if !IsDir(nested) {
		t.Fatalf("expected %s to be a directory", nested)
	}
	if IsDir(filepath.Join(tempDir, "missing")) {
		t.Fatal("missing path should not be a directory")
	}

	empty, err := IsEmpty(nested)
	if err != nil {
		t.Fatalf("IsEmpty() error = %v", err)
	}
	if !empty {
		t.Fatal("new directory should be empty")
	}

	filePath := filepath.Join(nested, "file.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	empty, err = IsEmpty(nested)
	if err != nil {
		t.Fatalf("IsEmpty() error = %v", err)
	}
	if empty {
		t.Fatal("directory with file should not be empty")
	}

	size, err := DirSize(tempDir)
	if err != nil {
		t.Fatalf("DirSize() error = %v", err)
	}
	if size <= 0 {
		t.Fatalf("DirSize() = %f, want positive", size)
	}

	if Ext("archive.tar.gz") != "gz" {
		t.Fatalf("Ext() = %q, want gz", Ext("archive.tar.gz"))
	}
	if GetBaseName(filePath) != "file.txt" {
		t.Fatalf("GetBaseName() = %q, want file.txt", GetBaseName(filePath))
	}
}

func TestPathHelpers(t *testing.T) {
	if Join("/", "tmp", "..", "data") != "/data" {
		t.Fatalf("Join() returned %q", Join("/", "tmp", "..", "data"))
	}

	dir, file := Split("/tmp/file.txt")
	if dir != "/tmp/" || file != "file.txt" {
		t.Fatalf("Split() = (%q, %q), want (/tmp/, file.txt)", dir, file)
	}
}

func TestFilterAndSortValidSegmentDirs(t *testing.T) {
	tempDir := t.TempDir()
	names := []string{"segment_10", "segment_2", "segment_bad", "bad", "segment_1"}
	for _, name := range names {
		if err := os.Mkdir(filepath.Join(tempDir, name), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(tempDir, "segment_3"), []byte("not a dir"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}

	filtered := FilterValidSegmentDirs(entries)
	SortFileNameAscend(filtered)

	var got []string
	for _, entry := range filtered {
		got = append(got, entry.Name())
	}
	want := []string{"segment_1", "segment_2", "segment_10"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered names = %#v, want %#v", got, want)
	}
}

func TestRemoveIndex(t *testing.T) {
	tempDir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(tempDir, name), nil, 0644); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	got := RemoveIndex(entries, 1)
	if len(got) != 2 || got[0].Name() != "a" || got[1].Name() != "c" {
		t.Fatalf("RemoveIndex() left %#v", got)
	}
}

func TestDeleteDir(t *testing.T) {
	tempDir := t.TempDir()
	target := filepath.Join(tempDir, "to-delete")
	if err := CreateDirPath(target); err != nil {
		t.Fatalf("CreateDirPath() error = %v", err)
	}
	if err := DeleteDir(target); err != nil {
		t.Fatalf("DeleteDir() error = %v", err)
	}
	if Exists(target) {
		t.Fatalf("%s still exists after DeleteDir", target)
	}
}
