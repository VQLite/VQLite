package conc

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog/log"
	uatomic "go.uber.org/atomic"
)

// copy from Milvus: milvus/internal/querynodev2/segments/pool.go

var (
	// Use separate pool for search/query
	// and other operations (insert/delete/statistics/etc.)
	// since in concurrent situation, there operation may block each other in high payload

	sqp     uatomic.Pointer[Pool[any]]
	sqOnce  sync.Once
	dp      uatomic.Pointer[Pool[any]]
	dynOnce sync.Once

	searchPoolSize  atomic.Int64
	dynamicPoolSize atomic.Int64
)

const (
	cgoSearchPoolName  = "search"
	cgoDynamicPoolName = "dynamic"
)

// initSQPool initialize
func initSQPool() {
	sqOnce.Do(func() {
		size := configuredPoolSize(&searchPoolSize)
		pool := NewPool[any](
			size,
			WithPreAlloc(false),
			WithDisablePurge(true),
		)

		WarmupPool(pool, runtime.LockOSThread)

		sqp.Store(pool)
		log.Info().Str("pool", cgoSearchPoolName).Int("size", size).Msg("cgo pool initialized")
	})
}

// initDynamicPool initialize
func initDynamicPool() {
	dynOnce.Do(func() {
		size := configuredPoolSize(&dynamicPoolSize)
		pool := NewPool[any](
			size,
			WithPreAlloc(false),
			WithDisablePurge(false),
			WithPreHandler(runtime.LockOSThread), // lock os thread for cgo thread disposal
		)

		dp.Store(pool)
		log.Info().Str("pool", cgoDynamicPoolName).Int("size", size).Msg("cgo pool initialized")
	})
}

// ConfigureCGOPools sets search and dynamic cgo pool sizes. A non-positive
// size means runtime.GOMAXPROCS(0). Existing pools are resized in place.
func ConfigureCGOPools(searchSize, dynamicSize int) {
	searchSize = normalizePoolSize(searchSize)
	dynamicSize = normalizePoolSize(dynamicSize)

	searchPoolSize.Store(int64(searchSize))
	dynamicPoolSize.Store(int64(dynamicSize))

	if pool := sqp.Load(); pool != nil && !pool.IsClosed() {
		if err := pool.Resize(searchSize); err != nil {
			log.Warn().Err(err).Str("pool", cgoSearchPoolName).Int("size", searchSize).Msg("resize cgo pool failed")
		} else {
			WarmupPool(pool, runtime.LockOSThread)
			log.Info().Str("pool", cgoSearchPoolName).Int("size", searchSize).Msg("cgo pool resized")
		}
	}
	if pool := dp.Load(); pool != nil && !pool.IsClosed() {
		if err := pool.Resize(dynamicSize); err != nil {
			log.Warn().Err(err).Str("pool", cgoDynamicPoolName).Int("size", dynamicSize).Msg("resize cgo pool failed")
		} else {
			log.Info().Str("pool", cgoDynamicPoolName).Int("size", dynamicSize).Msg("cgo pool resized")
		}
	}
}

func normalizePoolSize(size int) int {
	if size <= 0 {
		return runtime.GOMAXPROCS(0)
	}
	return size
}

func configuredPoolSize(size *atomic.Int64) int {
	return normalizePoolSize(int(size.Load()))
}

// GetSQPool returns the singleton conc instance.
func GetSQPool() *Pool[any] {
	initSQPool()
	return sqp.Load()
}

// GetDynamicPool returns the singleton conc instance.
func GetDynamicPool() *Pool[any] {
	initDynamicPool()
	return dp.Load()
}

type PoolStats struct {
	Name    string
	Cap     int
	Running int
	Free    int
	Waiting int
	Closed  bool
}

func SnapshotCGOPoolStats() []PoolStats {
	return []PoolStats{
		snapshotPoolStats(cgoSearchPoolName, sqp.Load()),
		snapshotPoolStats(cgoDynamicPoolName, dp.Load()),
	}
}

func snapshotPoolStats(name string, pool *Pool[any]) PoolStats {
	if pool == nil {
		return PoolStats{Name: name}
	}
	return PoolStats{
		Name:    name,
		Cap:     pool.Cap(),
		Running: pool.Running(),
		Free:    pool.Free(),
		Waiting: pool.Waiting(),
		Closed:  pool.IsClosed(),
	}
}
