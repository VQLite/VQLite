package conc

import (
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestPoolSubmitRunsTaskAndPreHandler(t *testing.T) {
	var preHandled int32
	pool := NewPool[int](2, WithPreHandler(func() {
		atomic.AddInt32(&preHandled, 1)
	}))
	defer pool.Release()

	future := pool.Submit(func() (int, error) {
		return 7, nil
	})

	value, err := future.Await()
	if err != nil {
		t.Fatalf("Await() error = %v", err)
	}
	if value != 7 {
		t.Fatalf("Await() value = %d, want 7", value)
	}
	if atomic.LoadInt32(&preHandled) != 1 {
		t.Fatalf("preHandler count = %d, want 1", preHandled)
	}
	if pool.Cap() != 2 {
		t.Fatalf("Cap() = %d, want 2", pool.Cap())
	}
	if pool.Free() < 0 {
		t.Fatalf("Free() = %d, want non-negative", pool.Free())
	}
	if pool.Running() < 0 {
		t.Fatalf("Running() = %d, want non-negative", pool.Running())
	}
	if pool.Waiting() < 0 {
		t.Fatalf("Waiting() = %d, want non-negative", pool.Waiting())
	}
	if !future.Done() {
		t.Fatal("Done() = false after Await")
	}
}

func TestPoolSubmitReturnsTaskError(t *testing.T) {
	expected := errors.New("task failed")
	pool := NewPool[int](1)
	defer pool.Release()

	future := pool.Submit(func() (int, error) {
		return 0, expected
	})

	_, err := future.Await()
	if !errors.Is(err, expected) {
		t.Fatalf("Await() error = %v, want %v", err, expected)
	}
}

func TestPoolSubmitReturnsSubmitError(t *testing.T) {
	pool := NewPool[int](1)
	pool.Release()

	future := pool.Submit(func() (int, error) {
		return 1, nil
	})

	if _, err := future.Await(); err == nil {
		t.Fatal("expected submit error after release")
	}
	if !future.Done() {
		t.Fatal("Done() = false after submit error")
	}
}

func TestPoolSubmitConcealsPanic(t *testing.T) {
	var handled int32
	pool := NewPool[int](
		1,
		WithConcealPanic(true),
		WithPanicHandler(func(any) {
			atomic.AddInt32(&handled, 1)
		}),
	)
	defer pool.Release()

	future := pool.Submit(func() (int, error) {
		panic("boom")
	})

	_, err := future.Await()
	if err == nil {
		t.Fatal("expected panic to be returned as future error")
	}
	if atomic.LoadInt32(&handled) != 1 {
		t.Fatalf("panic handler count = %d, want 1", handled)
	}
	if !future.Done() {
		t.Fatal("Done() = false after panic")
	}
}

func TestPoolResize(t *testing.T) {
	pool := NewPool[int](1)
	defer pool.Release()

	if err := pool.Resize(2); err != nil {
		t.Fatalf("Resize() error = %v", err)
	}
	if pool.Cap() != 2 {
		t.Fatalf("Cap() = %d, want 2", pool.Cap())
	}
	if err := pool.Resize(0); err == nil {
		t.Fatal("expected resize error for non-positive size")
	}

	preAllocPool := NewPool[int](1, WithPreAlloc(true))
	defer preAllocPool.Release()
	if err := preAllocPool.Resize(2); err == nil {
		t.Fatal("expected resize error for pre-alloc pool")
	}
}

func TestPoolReleaseTimeoutAndIsClosed(t *testing.T) {
	pool := NewPool[int](1)
	if pool.IsClosed() {
		t.Fatal("new pool is closed")
	}
	if err := pool.ReleaseTimeout(time.Second); err != nil {
		t.Fatalf("ReleaseTimeout() error = %v", err)
	}
	if !pool.IsClosed() {
		t.Fatal("pool is not closed after ReleaseTimeout")
	}
}

func TestWarmupPool(t *testing.T) {
	pool := NewPool[int](2)
	defer pool.Release()

	var warmed int32
	WarmupPool(pool, func() {
		atomic.AddInt32(&warmed, 1)
	})

	if atomic.LoadInt32(&warmed) != 2 {
		t.Fatalf("warmup count = %d, want 2", warmed)
	}
}

func TestSingletonPools(t *testing.T) {
	if GetSQPool() == nil {
		t.Fatal("GetSQPool() returned nil")
	}
	if GetDynamicPool() == nil {
		t.Fatal("GetDynamicPool() returned nil")
	}
	defaultPool := NewDefaultPool[int]()
	defer defaultPool.Release()
	if defaultPool.Cap() <= 0 {
		t.Fatalf("NewDefaultPool cap = %d, want positive", defaultPool.Cap())
	}
}

func TestConfigureCGOPoolsResizesSingletonPools(t *testing.T) {
	search := GetSQPool()
	dynamic := GetDynamicPool()
	originalSearchCap := search.Cap()
	originalDynamicCap := dynamic.Cap()
	t.Cleanup(func() {
		ConfigureCGOPools(originalSearchCap, originalDynamicCap)
	})

	ConfigureCGOPools(1, 2)

	if got := GetSQPool().Cap(); got != 1 {
		t.Fatalf("search pool cap = %d, want 1", got)
	}
	if got := GetDynamicPool().Cap(); got != 2 {
		t.Fatalf("dynamic pool cap = %d, want 2", got)
	}
}

func TestConfigureCGOPoolsUsesGOMAXPROCSForNonPositiveSizes(t *testing.T) {
	search := GetSQPool()
	dynamic := GetDynamicPool()
	originalSearchCap := search.Cap()
	originalDynamicCap := dynamic.Cap()
	t.Cleanup(func() {
		ConfigureCGOPools(originalSearchCap, originalDynamicCap)
	})

	ConfigureCGOPools(0, -1)

	want := runtime.GOMAXPROCS(0)
	if got := GetSQPool().Cap(); got != want {
		t.Fatalf("search pool cap = %d, want %d", got, want)
	}
	if got := GetDynamicPool().Cap(); got != want {
		t.Fatalf("dynamic pool cap = %d, want %d", got, want)
	}
}

func TestSnapshotCGOPoolStats(t *testing.T) {
	GetSQPool()
	GetDynamicPool()

	stats := SnapshotCGOPoolStats()
	if len(stats) != 2 {
		t.Fatalf("stats length = %d, want 2", len(stats))
	}
	for _, stat := range stats {
		if stat.Name == "" {
			t.Fatal("pool stat name is empty")
		}
		if stat.Cap <= 0 {
			t.Fatalf("%s cap = %d, want positive", stat.Name, stat.Cap)
		}
	}
}

func TestPoolOptions(t *testing.T) {
	pool := NewPool[int](
		1,
		WithPreAlloc(false),
		WithNonBlocking(false),
		WithDisablePurge(true),
		WithExpiryDuration(time.Second),
		WithConcealPanic(true),
		WithPanicHandler(func(any) {}),
	)
	defer pool.Release()

	if pool == nil {
		t.Fatal("expected pool")
	}
}
