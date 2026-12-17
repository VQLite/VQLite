package utils

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueueWorkerProcessesJobs(t *testing.T) {
	queue := NewQueue("test")
	workerDone := make(chan bool, 1)
	go func() {
		workerDone <- NewWorker(queue).DoWork()
	}()

	var count int32
	queue.AddJobs([]Job{
		{Name: "one", Action: func() error {
			atomic.AddInt32(&count, 1)
			return nil
		}},
		{Name: "two", Action: func() error {
			atomic.AddInt32(&count, 1)
			return errors.New("still counted")
		}},
	})

	select {
	case ok := <-workerDone:
		if !ok {
			t.Fatal("DoWork() = false, want true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not finish")
	}

	if got := atomic.LoadInt32(&count); got != 2 {
		t.Fatalf("processed jobs = %d, want 2", got)
	}
}
