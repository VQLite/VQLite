package conc

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestGoFutureSuccess(t *testing.T) {
	future := Go(func() (int, error) {
		return 42, nil
	})

	select {
	case <-future.Inner():
	case <-time.After(time.Second):
		t.Fatal("future did not complete")
	}

	value, err := future.Await()
	if err != nil {
		t.Fatalf("Await() error = %v", err)
	}
	if value != 42 {
		t.Fatalf("Await() value = %d, want 42", value)
	}
	if got := future.Value(); got != 42 {
		t.Fatalf("Value() = %d, want 42", got)
	}
	if !future.OK() {
		t.Fatal("OK() = false, want true")
	}
	if !future.Done() {
		t.Fatal("Done() = false after completion")
	}
}

func TestGoFutureErrorAndAwaitAll(t *testing.T) {
	expected := errors.New("boom")
	future := Go(func() (int, error) {
		return 0, expected
	})

	if err := AwaitAll(future); !errors.Is(err, expected) {
		t.Fatalf("AwaitAll() error = %v, want %v", err, expected)
	}
	if future.Err() == nil {
		t.Fatal("Err() = nil, want error")
	}
}

func TestBlockOnAllWaitsForEveryFuture(t *testing.T) {
	expected := errors.New("boom")
	var completed int32
	futures := make([]*Future[int], 3)
	for i := range futures {
		delay := time.Duration(i) * 20 * time.Millisecond
		futures[i] = Go(func() (int, error) {
			time.Sleep(delay)
			atomic.AddInt32(&completed, 1)
			return 0, expected
		})
	}

	if err := BlockOnAll(futures...); !errors.Is(err, expected) {
		t.Fatalf("BlockOnAll() error = %v, want %v", err, expected)
	}
	if got := atomic.LoadInt32(&completed); got != int32(len(futures)) {
		t.Fatalf("completed = %d, want %d", got, len(futures))
	}
}
