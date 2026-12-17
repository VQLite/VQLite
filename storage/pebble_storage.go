package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"vqlite/utils"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/bloom"
	"github.com/cockroachdb/pebble/v2/sstable"
	"github.com/rs/zerolog/log"
)

const (
	minAutoMemoryBudgetBytes = 32 << 30
	maxAutoMemoryBudgetBytes = 256 << 30
	minMemoryBudgetBytes     = 1 << 30
	maxMemTableSize          = 1 << 30
	defaultStableLSMTimeout  = 10 * time.Minute
)

var availableMemory = utils.GetAvailableMemory

var (
	ErrStorageClosed     = errors.New("pebble storage is closed")
	ErrInvalidDurability = errors.New("invalid pebble storage durability")
	ErrEmptyPrefix       = errors.New("empty prefix is not allowed")
)

type Durability string

const (
	DurabilityAsync Durability = "async"
	DurabilitySync  Durability = "sync"
)

// Config 数据库初始化配置
type Config struct {
	// StoragePath 数据存储路径
	StoragePath string

	// MemoryLimitBytes 是用于 Pebble block cache 和 memtable 的调参预算。
	// 它不是整个数据库大小上限；未设置或设置为 0 时会在启动时按已有数据大小自动估算。
	MemoryLimitBytes uint64

	// WriteDurability controls single-key Set/Delete/DeleteRange writes.
	// Empty defaults to async to preserve the historical fast-write behavior.
	WriteDurability Durability

	// BatchDurability controls BatchSet/BatchDelete commits.
	// Empty defaults to sync to preserve the historical batch durability behavior.
	BatchDurability Durability
}

// BatchItem 批量写入项
type BatchItem struct {
	Key   []byte
	Value []byte
}

type PebbleStorageManager struct {
	db                *pebble.DB
	opts              *pebble.Options
	path              string
	writeOptions      *pebble.WriteOptions
	batchWriteOptions *pebble.WriteOptions
	mu                sync.RWMutex
	closeOnce         sync.Once
	closeErr          error
}

// NewPebbleStorageManager 创建并自动调优 Pebble 实例
func NewPebbleStorageManager(cfg Config) (*PebbleStorageManager, error) {
	if cfg.StoragePath == "" {
		return nil, fmt.Errorf("storage path is required")
	}

	memoryLimitBytes, memoryAuto, dataSizeBytes, availableMemoryBytes := resolveMemoryLimitBytes(cfg)
	if memoryLimitBytes == 0 {
		return nil, fmt.Errorf("pebble memory budget resolved to 0")
	}

	writeOptions, err := writeOptionsForDurability(cfg.WriteDurability, DurabilityAsync)
	if err != nil {
		return nil, fmt.Errorf("%w: write durability %q", ErrInvalidDurability, cfg.WriteDurability)
	}
	batchWriteOptions, err := writeOptionsForDurability(cfg.BatchDurability, DurabilitySync)
	if err != nil {
		return nil, fmt.Errorf("%w: batch durability %q", ErrInvalidDurability, cfg.BatchDurability)
	}

	blockCacheSize, memTableSize := calculateMemoryTuning(memoryLimitBytes)
	numCPU := runtime.NumCPU()
	maxCompactions := 3
	if numCPU >= 16 {
		maxCompactions = 6
	} else if numCPU >= 8 {
		maxCompactions = 4
	}

	cache := pebble.NewCache(blockCacheSize)
	opts := &pebble.Options{
		Cache:        cache,
		MemTableSize: uint64(memTableSize),
		CompactionConcurrencyRange: func() (int, int) {
			return 1, maxCompactions
		},
		WALBytesPerSync: 0,
	}
	opts.EnsureDefaults()

	for i := range opts.Levels {
		opts.Levels[i].Compression = func() *sstable.CompressionProfile {
			return sstable.ZstdCompression
		}
		opts.Levels[i].FilterPolicy = bloom.FilterPolicy(10)
	}

	log.Info().
		Str("path", cfg.StoragePath).
		Int64("cache_mb", blockCacheSize/1024/1024).
		Int64("memtable_mb", memTableSize/1024/1024).
		Int("compactions", maxCompactions).
		Str("compression", "zstd").
		Bool("memory_auto", memoryAuto).
		Uint64("data_size_gb", bytesToGiB(dataSizeBytes)).
		Uint64("available_memory_gb", bytesToGiB(availableMemoryBytes)).
		Str("write_durability", string(normalizeDurability(cfg.WriteDurability, DurabilityAsync))).
		Str("batch_durability", string(normalizeDurability(cfg.BatchDurability, DurabilitySync))).
		Msg("pebble config")

	db, err := pebble.Open(cfg.StoragePath, opts)
	if err != nil {
		cache.Unref()
		return nil, fmt.Errorf("failed to open pebble database: %v", err)
	}

	return &PebbleStorageManager{
		db:                db,
		opts:              opts,
		path:              cfg.StoragePath,
		writeOptions:      writeOptions,
		batchWriteOptions: batchWriteOptions,
	}, nil
}

func resolveMemoryLimitBytes(cfg Config) (memoryLimitBytes uint64, auto bool, dataSizeBytes uint64, availableMemoryBytes uint64) {
	if cfg.MemoryLimitBytes > 0 {
		return cfg.MemoryLimitBytes, false, 0, 0
	}

	dataSizeBytes, err := directorySize(cfg.StoragePath)
	if err != nil {
		log.Warn().Err(err).Str("path", cfg.StoragePath).Msg("failed to estimate pebble data size, using empty data size for auto memory budget")
		dataSizeBytes = 0
	}
	availableMemoryBytes = availableMemory()
	return calculateAutoMemoryBudget(dataSizeBytes, availableMemoryBytes), true, dataSizeBytes, availableMemoryBytes
}

func calculateAutoMemoryBudget(dataSizeBytes uint64, availableMemoryBytes uint64) uint64 {
	target := uint64(minAutoMemoryBudgetBytes)
	if dataSizeBytes > 0 {
		target = nextPowerOfTwoGiB(saturatingMulDiv(dataSizeBytes, 5, 4))
		if target < minAutoMemoryBudgetBytes {
			target = minAutoMemoryBudgetBytes
		}
	}
	if target > maxAutoMemoryBudgetBytes {
		target = maxAutoMemoryBudgetBytes
	}

	if availableMemoryBytes == 0 {
		return target
	}
	availableCap := roundDownToGiB(saturatingMulDiv(availableMemoryBytes, 35, 100))
	if availableCap < minMemoryBudgetBytes {
		availableCap = minMemoryBudgetBytes
	}
	if target > availableCap {
		return availableCap
	}
	return target
}

func directorySize(path string) (uint64, error) {
	if path == "" {
		return 0, nil
	}
	var total uint64
	err := filepath.WalkDir(path, func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if info.Size() > 0 {
			total += uint64(info.Size())
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	return total, err
}

func saturatingMulDiv(value uint64, multiplier uint64, divisor uint64) uint64 {
	if divisor == 0 {
		return value
	}
	if value > ^uint64(0)/multiplier {
		return ^uint64(0) / divisor
	}
	return value * multiplier / divisor
}

func nextPowerOfTwoGiB(value uint64) uint64 {
	value = roundUpToGiB(value)
	if value <= 1 {
		return 1
	}
	if bits.OnesCount64(value) == 1 {
		return value
	}
	if value > 1<<63 {
		return ^uint64(0)
	}
	return 1 << bits.Len64(value)
}

func roundUpToGiB(value uint64) uint64 {
	const gib = uint64(1 << 30)
	if value == 0 {
		return 0
	}
	if value > ^uint64(0)-gib+1 {
		return ^uint64(0)
	}
	return ((value + gib - 1) / gib) * gib
}

func roundDownToGiB(value uint64) uint64 {
	const gib = uint64(1 << 30)
	return (value / gib) * gib
}

func bytesToGiB(value uint64) uint64 {
	return value / (1 << 30)
}

func calculateMemoryTuning(memoryLimitBytes uint64) (cacheSize int64, memTableSize int64) {
	memTableSize = int64(float64(memoryLimitBytes) * 0.25)
	if memTableSize > maxMemTableSize {
		memTableSize = maxMemTableSize
	}
	if memTableSize < 256<<10 {
		memTableSize = 256 << 10
	}

	cacheSize = int64(memoryLimitBytes) - memTableSize
	if cacheSize < 1<<20 {
		cacheSize = 1 << 20
	}
	return cacheSize, memTableSize
}

func normalizeDurability(durability Durability, defaultDurability Durability) Durability {
	if durability == "" {
		return defaultDurability
	}
	return durability
}

func writeOptionsForDurability(durability Durability, defaultDurability Durability) (*pebble.WriteOptions, error) {
	switch normalizeDurability(durability, defaultDurability) {
	case DurabilityAsync:
		return pebble.NoSync, nil
	case DurabilitySync:
		return pebble.Sync, nil
	default:
		return nil, ErrInvalidDurability
	}
}

func prefixUpperBound(prefix []byte) []byte {
	upper := append([]byte(nil), prefix...)
	for i := len(upper) - 1; i >= 0; i-- {
		if upper[i] != 0xff {
			upper[i]++
			return upper[:i+1]
		}
	}
	return nil
}

func (pm *PebbleStorageManager) currentDBLocked() (*pebble.DB, error) {
	if pm == nil || pm.db == nil {
		return nil, ErrStorageClosed
	}
	return pm.db, nil
}

func (pm *PebbleStorageManager) readDB() (*pebble.DB, func(), error) {
	if pm == nil {
		return nil, func() {}, ErrStorageClosed
	}
	pm.mu.RLock()
	db, err := pm.currentDBLocked()
	if err != nil {
		pm.mu.RUnlock()
		return nil, func() {}, err
	}
	return db, pm.mu.RUnlock, nil
}

// Close 关闭数据库并释放资源
func (pm *PebbleStorageManager) Close() error {
	if pm == nil {
		return nil
	}
	pm.closeOnce.Do(func() {
		pm.mu.Lock()
		defer pm.mu.Unlock()

		if pm.db != nil {
			pm.closeErr = pm.db.Close()
			pm.db = nil
		}
		if pm.opts != nil && pm.opts.Cache != nil {
			pm.opts.Cache.Unref()
			pm.opts.Cache = nil
		}
	})
	return pm.closeErr
}

// Set 单条写入 (异步落盘，高性能)
func (pm *PebbleStorageManager) Set(key, value []byte) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}
	return db.Set(key, value, pm.writeOptions)
}

// Get 读取数据
func (pm *PebbleStorageManager) Get(key []byte) ([]byte, bool, error) {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return nil, false, err
	}

	value, closer, err := db.Get(key)
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}

	result := make([]byte, len(value))
	copy(result, value)

	if err := closer.Close(); err != nil {
		return nil, false, err
	}
	return result, true, nil
}

// Delete 单条删除
func (pm *PebbleStorageManager) Delete(key []byte) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}
	return db.Delete(key, pm.writeOptions)
}

// DeleteRange 范围删除 (秒删 Segment 必备)
// startKey 包含, endKey 不包含
func (pm *PebbleStorageManager) DeleteRange(startKey, endKey []byte) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}
	return db.DeleteRange(startKey, endKey, pm.writeOptions)
}

func (pm *PebbleStorageManager) DeletePrefix(prefix []byte) error {
	if len(prefix) == 0 {
		return ErrEmptyPrefix
	}
	upper := prefixUpperBound(prefix)
	if upper != nil {
		return pm.DeleteRange(prefix, upper)
	}

	var keys [][]byte
	if err := pm.ScanPrefix(prefix, func(key, _ []byte) error {
		keys = append(keys, append([]byte(nil), key...))
		return nil
	}); err != nil {
		return err
	}
	return pm.BatchDelete(keys)
}

// BatchSet 批量写入 (导入上亿数据专用)
func (pm *PebbleStorageManager) BatchSet(items []BatchItem) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}

	batch := db.NewBatch()
	defer batch.Close()

	for _, item := range items {
		if err := batch.Set(item.Key, item.Value, nil); err != nil {
			return err
		}
	}

	return batch.Commit(pm.batchWriteOptions)
}

// BatchDelete 批量删除
func (pm *PebbleStorageManager) BatchDelete(keys [][]byte) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}

	batch := db.NewBatch()
	defer batch.Close()

	for _, key := range keys {
		if err := batch.Delete(key, nil); err != nil {
			return err
		}
	}
	return batch.Commit(pm.batchWriteOptions)
}

// Scan 范围扫描 (Zero-Copy 优化版)
// 注意：回调函数 fn 中的 key 和 value 仅在当前回调执行期间有效！
// 如果需要保留数据，请在 fn 内部自行 copy。
func (pm *PebbleStorageManager) Scan(startKey, endKey []byte, fn func(key, value []byte) error) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}

	iter, err := db.NewIter(&pebble.IterOptions{
		LowerBound: startKey,
		UpperBound: endKey,
	})
	if err != nil {
		return fmt.Errorf("failed to create iterator: %v", err)
	}
	defer iter.Close()

	for iter.First(); iter.Valid(); iter.Next() {
		if err := fn(iter.Key(), iter.Value()); err != nil {
			return err
		}
	}

	return iter.Error()
}

func (pm *PebbleStorageManager) ScanPrefix(prefix []byte, fn func(key, value []byte) error) error {
	if len(prefix) == 0 {
		return pm.Scan(nil, nil, fn)
	}
	return pm.Scan(prefix, prefixUpperBound(prefix), func(key, value []byte) error {
		if !bytes.HasPrefix(key, prefix) {
			return nil
		}
		return fn(key, value)
	})
}

// GetStats 获取监控指标
func (pm *PebbleStorageManager) GetStats() map[string]interface{} {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return map[string]interface{}{
			"error": err.Error(),
		}
	}

	metrics := db.Metrics()
	return map[string]interface{}{
		"disk_usage_bytes":   metrics.DiskSpaceUsage(),      // 磁盘总占用
		"memtable_size":      metrics.MemTable.Size,         // 当前内存表大小
		"block_cache_size":   metrics.BlockCache.Size,       // 缓存占用
		"compact_count":      metrics.Compact.Count,         // 压缩次数
		"compact_debt":       metrics.Compact.EstimatedDebt, // 压缩积压债 (0=健康)
		"read_amplification": metrics.ReadAmp(),             // 读放大
	}
}

// WaitForStableLSM 等待数据落盘稳定
// 建议在批量导入完成后调用，确保没有积压的压缩任务，保证后续读性能
func (pm *PebbleStorageManager) WaitForStableLSM() error {
	ctx, cancel := context.WithTimeout(context.Background(), defaultStableLSMTimeout)
	defer cancel()
	return pm.WaitForStableLSMContext(ctx)
}

func (pm *PebbleStorageManager) WaitForStableLSMContext(ctx context.Context) error {
	db, unlock, err := pm.readDB()
	defer unlock()
	if err != nil {
		return err
	}

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for stable LSM: %w", ctx.Err())
		case <-ticker.C:
			metrics := db.Metrics()
			// 判定标准：
			// 1. EstimatedDebt == 0: 没有急需压缩的数据量
			// 2. MemTable.Count <= 1: 内存表已大部分刷盘
			if metrics.Compact.EstimatedDebt == 0 && metrics.MemTable.Count <= 1 {
				return nil
			}
		}
	}
}
