package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func newTestPebbleStorage(t *testing.T) *PebbleStorageManager {
	t.Helper()
	manager, err := NewPebbleStorageManager(Config{
		StoragePath:      t.TempDir(),
		MemoryLimitBytes: 1 << 20,
	})
	if err != nil {
		t.Fatalf("NewPebbleStorageManager() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
	return manager
}

func TestPebbleStorageSetGetDelete(t *testing.T) {
	manager := newTestPebbleStorage(t)

	if err := manager.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatalf("Set() error = %v", err)
	}

	got, found, err := manager.Get([]byte("key"))
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !found {
		t.Fatal("Get() found = false, want true")
	}
	if !bytes.Equal(got, []byte("value")) {
		t.Fatalf("Get() = %q, want value", got)
	}

	got[0] = 'V'
	again, found, err := manager.Get([]byte("key"))
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !found {
		t.Fatal("Get() found = false, want true")
	}
	if !bytes.Equal(again, []byte("value")) {
		t.Fatalf("Get() did not return a copy: %q", again)
	}

	if err := manager.Delete([]byte("key")); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	missing, found, err := manager.Get([]byte("key"))
	if err != nil {
		t.Fatalf("Get() after delete error = %v", err)
	}
	if found {
		t.Fatal("Get() after delete found = true, want false")
	}
	if missing != nil {
		t.Fatalf("missing value = %q, want nil", missing)
	}
}

func TestPebbleStorageBatchAndScan(t *testing.T) {
	manager := newTestPebbleStorage(t)

	items := []BatchItem{
		{Key: []byte("doc/1"), Value: []byte("one")},
		{Key: []byte("doc/2"), Value: []byte("two")},
		{Key: []byte("other/1"), Value: []byte("skip")},
	}
	if err := manager.BatchSet(items); err != nil {
		t.Fatalf("BatchSet() error = %v", err)
	}

	got := make(map[string]string)
	if err := manager.Scan([]byte("doc/"), []byte("doc0"), func(key, value []byte) error {
		got[string(append([]byte(nil), key...))] = string(append([]byte(nil), value...))
		return nil
	}); err != nil {
		t.Fatalf("Scan() error = %v", err)
	}

	want := map[string]string{"doc/1": "one", "doc/2": "two"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Scan() = %#v, want %#v", got, want)
	}

	if err := manager.BatchDelete([][]byte{[]byte("doc/1"), []byte("doc/2")}); err != nil {
		t.Fatalf("BatchDelete() error = %v", err)
	}
	missing, found, err := manager.Get([]byte("doc/1"))
	if err != nil {
		t.Fatalf("Get() after BatchDelete error = %v", err)
	}
	if found {
		t.Fatal("Get() after BatchDelete found = true, want false")
	}
	if missing != nil {
		t.Fatalf("deleted value = %q, want nil", missing)
	}
}

func TestPebbleStorageDeleteRange(t *testing.T) {
	manager := newTestPebbleStorage(t)

	if err := manager.BatchSet([]BatchItem{
		{Key: []byte("seg/1"), Value: []byte("one")},
		{Key: []byte("seg/2"), Value: []byte("two")},
		{Key: []byte("segx/1"), Value: []byte("keep")},
	}); err != nil {
		t.Fatalf("BatchSet() error = %v", err)
	}

	if err := manager.DeleteRange([]byte("seg/"), []byte("seg0")); err != nil {
		t.Fatalf("DeleteRange() error = %v", err)
	}

	missing, found, err := manager.Get([]byte("seg/1"))
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if found {
		t.Fatal("Get() after DeleteRange found = true, want false")
	}
	if missing != nil {
		t.Fatalf("range-deleted value = %q, want nil", missing)
	}
	kept, found, err := manager.Get([]byte("segx/1"))
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !found {
		t.Fatal("Get() kept found = false, want true")
	}
	if !bytes.Equal(kept, []byte("keep")) {
		t.Fatalf("kept value = %q, want keep", kept)
	}
}

func TestPebbleStoragePrefixScanAndDelete(t *testing.T) {
	manager := newTestPebbleStorage(t)

	if err := manager.BatchSet([]BatchItem{
		{Key: []byte("doc/1"), Value: []byte("one")},
		{Key: []byte("doc/2"), Value: []byte("two")},
		{Key: []byte("doc0"), Value: []byte("keep")},
		{Key: []byte("other/1"), Value: []byte("skip")},
	}); err != nil {
		t.Fatalf("BatchSet() error = %v", err)
	}

	got := make(map[string]string)
	if err := manager.ScanPrefix([]byte("doc/"), func(key, value []byte) error {
		got[string(append([]byte(nil), key...))] = string(append([]byte(nil), value...))
		return nil
	}); err != nil {
		t.Fatalf("ScanPrefix() error = %v", err)
	}
	want := map[string]string{"doc/1": "one", "doc/2": "two"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ScanPrefix() = %#v, want %#v", got, want)
	}

	if err := manager.DeletePrefix([]byte("doc/")); err != nil {
		t.Fatalf("DeletePrefix() error = %v", err)
	}
	for _, key := range [][]byte{[]byte("doc/1"), []byte("doc/2")} {
		if _, found, err := manager.Get(key); err != nil || found {
			t.Fatalf("Get(%q) found=%v err=%v, want found=false nil error", key, found, err)
		}
	}
	if got, found, err := manager.Get([]byte("doc0")); err != nil || !found || !bytes.Equal(got, []byte("keep")) {
		t.Fatalf("Get(doc0) = %q found=%v err=%v, want keep true nil", got, found, err)
	}
}

func TestPebbleStorageDeletePrefixRejectsEmptyPrefix(t *testing.T) {
	manager := newTestPebbleStorage(t)
	if err := manager.DeletePrefix(nil); !errors.Is(err, ErrEmptyPrefix) {
		t.Fatalf("DeletePrefix(nil) error = %v, want ErrEmptyPrefix", err)
	}
}

func TestPebbleStorageScanPropagatesCallbackError(t *testing.T) {
	manager := newTestPebbleStorage(t)
	if err := manager.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatalf("Set() error = %v", err)
	}

	expected := errors.New("stop")
	err := manager.Scan([]byte("k"), []byte("l"), func(_, _ []byte) error {
		return expected
	})
	if !errors.Is(err, expected) {
		t.Fatalf("Scan() error = %v, want %v", err, expected)
	}
}

func TestPebbleStorageStatsAndWaitForStableLSM(t *testing.T) {
	manager := newTestPebbleStorage(t)
	if err := manager.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatalf("Set() error = %v", err)
	}

	stats := manager.GetStats()
	for _, key := range []string{"disk_usage_bytes", "memtable_size", "block_cache_size", "compact_count", "compact_debt", "read_amplification"} {
		if _, ok := stats[key]; !ok {
			t.Fatalf("stats missing %q", key)
		}
	}

	if err := manager.WaitForStableLSM(); err != nil {
		t.Fatalf("WaitForStableLSM() error = %v", err)
	}
}

func TestPebbleStorageWaitForStableLSMContextCancellation(t *testing.T) {
	manager := newTestPebbleStorage(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := manager.WaitForStableLSMContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitForStableLSMContext() error = %v, want context.Canceled", err)
	}
}

func TestPebbleStorageCloseIsIdempotent(t *testing.T) {
	manager := newTestPebbleStorage(t)
	if err := manager.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if err := manager.Set([]byte("key"), []byte("value")); !errors.Is(err, ErrStorageClosed) {
		t.Fatalf("Set() after Close error = %v, want ErrStorageClosed", err)
	}
}

func TestPebbleStorageCloseIsIdempotentForNilDB(t *testing.T) {
	manager := &PebbleStorageManager{}
	if err := manager.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestPebbleStorageNilReceiverReturnsClosedError(t *testing.T) {
	var manager *PebbleStorageManager
	if err := manager.Set([]byte("key"), []byte("value")); !errors.Is(err, ErrStorageClosed) {
		t.Fatalf("nil Set() error = %v, want ErrStorageClosed", err)
	}
	if _, _, err := manager.Get([]byte("key")); !errors.Is(err, ErrStorageClosed) {
		t.Fatalf("nil Get() error = %v, want ErrStorageClosed", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("nil Close() error = %v", err)
	}
}

func TestPebbleStorageConfigValidationAndTuning(t *testing.T) {
	if _, err := NewPebbleStorageManager(Config{}); err == nil {
		t.Fatal("NewPebbleStorageManager() with empty path expected error")
	}

	if _, err := NewPebbleStorageManager(Config{
		StoragePath:     t.TempDir(),
		WriteDurability: "durable-ish",
	}); !errors.Is(err, ErrInvalidDurability) {
		t.Fatalf("NewPebbleStorageManager() invalid write durability error = %v, want ErrInvalidDurability", err)
	}

	cacheSize, memTableSize := calculateMemoryTuning(1 << 20)
	if cacheSize != 1<<20 {
		t.Fatalf("cacheSize = %d, want 1MB floor", cacheSize)
	}
	if memTableSize != 256<<10 {
		t.Fatalf("memTableSize = %d, want 256KB floor", memTableSize)
	}

	cacheSize, memTableSize = calculateMemoryTuning(4 << 30)
	if cacheSize != 3<<30 {
		t.Fatalf("cacheSize = %d, want 3GB", cacheSize)
	}
	if memTableSize != maxMemTableSize {
		t.Fatalf("memTableSize = %d, want maxMemTableSize", memTableSize)
	}

	cacheSize, memTableSize = calculateMemoryTuning(64 << 30)
	if cacheSize != 63<<30 {
		t.Fatalf("cacheSize = %d, want 63GB", cacheSize)
	}
	if memTableSize != maxMemTableSize {
		t.Fatalf("memTableSize = %d, want maxMemTableSize", memTableSize)
	}
	if minAutoMemoryBudgetBytes != 32<<30 {
		t.Fatalf("minAutoMemoryBudgetBytes = %d, want 32GB", minAutoMemoryBudgetBytes)
	}
}

func TestPebbleStorageAutoMemoryBudget(t *testing.T) {
	tests := []struct {
		name      string
		dataSize  uint64
		available uint64
		want      uint64
	}{
		{name: "empty large machine", dataSize: 0, available: 512 << 30, want: 32 << 30},
		{name: "forty gb data", dataSize: 40 << 30, available: 512 << 30, want: 64 << 30},
		{name: "hundred gb data", dataSize: 100 << 30, available: 512 << 30, want: 128 << 30},
		{name: "two hundred gb data", dataSize: 200 << 30, available: 1 << 40, want: 256 << 30},
		{name: "available memory cap", dataSize: 100 << 30, available: 128 << 30, want: 44 << 30},
		{name: "unknown available memory", dataSize: 40 << 30, available: 0, want: 64 << 30},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := calculateAutoMemoryBudget(tt.dataSize, tt.available); got != tt.want {
				t.Fatalf("calculateAutoMemoryBudget() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestPebbleStorageDirectorySizeAndAutoResolve(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "metadata.gob"), bytes.Repeat([]byte("a"), 1024), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	nested := filepath.Join(dir, "segment_1")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(nested, "metadata.gob"), bytes.Repeat([]byte("b"), 2048), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	size, err := directorySize(dir)
	if err != nil {
		t.Fatalf("directorySize() error = %v", err)
	}
	if size != 3072 {
		t.Fatalf("directorySize() = %d, want 3072", size)
	}

	oldAvailableMemory := availableMemory
	availableMemory = func() uint64 { return 512 << 30 }
	defer func() { availableMemory = oldAvailableMemory }()

	budget, auto, dataSize, available := resolveMemoryLimitBytes(Config{StoragePath: dir})
	if !auto {
		t.Fatal("resolveMemoryLimitBytes() auto = false, want true")
	}
	if budget != minAutoMemoryBudgetBytes {
		t.Fatalf("resolveMemoryLimitBytes() budget = %d, want %d", budget, minAutoMemoryBudgetBytes)
	}
	if dataSize != 3072 {
		t.Fatalf("resolveMemoryLimitBytes() dataSize = %d, want 3072", dataSize)
	}
	if available != 512<<30 {
		t.Fatalf("resolveMemoryLimitBytes() available = %d, want 512GB", available)
	}

	budget, auto, dataSize, available = resolveMemoryLimitBytes(Config{
		StoragePath:      dir,
		MemoryLimitBytes: 8 << 30,
	})
	if auto {
		t.Fatal("resolveMemoryLimitBytes(explicit) auto = true, want false")
	}
	if budget != 8<<30 || dataSize != 0 || available != 0 {
		t.Fatalf("resolveMemoryLimitBytes(explicit) = budget %d data %d available %d, want 8GB 0 0", budget, dataSize, available)
	}
}

func TestPebbleStorageDurabilityDefaults(t *testing.T) {
	writeOptions, err := writeOptionsForDurability("", DurabilityAsync)
	if err != nil {
		t.Fatalf("writeOptionsForDurability(async default) error = %v", err)
	}
	if writeOptions.GetSync() {
		t.Fatal("async write options Sync = true, want false")
	}

	batchOptions, err := writeOptionsForDurability("", DurabilitySync)
	if err != nil {
		t.Fatalf("writeOptionsForDurability(sync default) error = %v", err)
	}
	if !batchOptions.GetSync() {
		t.Fatal("sync write options Sync = false, want true")
	}
}

func TestPebbleStorageScanPrefixAllFF(t *testing.T) {
	manager := newTestPebbleStorage(t)
	prefix := []byte{0xff}
	if err := manager.BatchSet([]BatchItem{
		{Key: []byte{0xff, 0x01}, Value: []byte("match")},
		{Key: []byte{0xfe}, Value: []byte("skip")},
	}); err != nil {
		t.Fatalf("BatchSet() error = %v", err)
	}

	var count int
	if err := manager.ScanPrefix(prefix, func(_, _ []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatalf("ScanPrefix() error = %v", err)
	}
	if count != 1 {
		t.Fatalf("ScanPrefix(0xff) count = %d, want 1", count)
	}

	if err := manager.DeletePrefix(prefix); err != nil {
		t.Fatalf("DeletePrefix(0xff) error = %v", err)
	}
	if _, found, err := manager.Get([]byte{0xff, 0x01}); err != nil || found {
		t.Fatalf("Get(0xff01) found=%v err=%v, want false nil", found, err)
	}
	if got, found, err := manager.Get([]byte{0xfe}); err != nil || !found || !bytes.Equal(got, []byte("skip")) {
		t.Fatalf("Get(0xfe) = %q found=%v err=%v, want skip true nil", got, found, err)
	}
}

func TestPebbleStorageWaitForStableLSMContextDeadline(t *testing.T) {
	manager := newTestPebbleStorage(t)

	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	err := manager.WaitForStableLSMContext(ctx)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitForStableLSMContext() error = %v, want nil or context deadline", err)
	}
}
