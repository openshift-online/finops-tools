package parallel

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkersOrDefault(t *testing.T) {
	if got := WorkersOrDefault(0); got != DefaultWorkers {
		t.Fatalf("WorkersOrDefault(0) = %d, want %d", got, DefaultWorkers)
	}
	if got := WorkersOrDefault(-1); got != DefaultWorkers {
		t.Fatalf("WorkersOrDefault(-1) = %d, want %d", got, DefaultWorkers)
	}
	if got := WorkersOrDefault(3); got != 3 {
		t.Fatalf("WorkersOrDefault(3) = %d, want 3", got)
	}
	if got := WorkersOrDefault(MaxWorkers); got != MaxWorkers {
		t.Fatalf("WorkersOrDefault(%d) = %d, want %d", MaxWorkers, got, MaxWorkers)
	}
	if got := WorkersOrDefault(MaxWorkers + 1); got != MaxWorkers {
		t.Fatalf("WorkersOrDefault(%d) = %d, want %d", MaxWorkers+1, got, MaxWorkers)
	}
}

func TestForEachSequential(t *testing.T) {
	var sum int
	err := ForEach(context.Background(), 1, 5, func(_ context.Context, i int) error {
		sum += i
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if sum != 10 {
		t.Fatalf("sum = %d, want 10", sum)
	}
}

func TestForEachPropagatesError(t *testing.T) {
	err := ForEach(context.Background(), 4, 8, func(_ context.Context, i int) error {
		if i == 3 {
			return errors.New("boom")
		}
		return nil
	})
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestForEachExecutesEveryIndexExactlyOnce(t *testing.T) {
	for _, tc := range []struct {
		name           string
		workers, count int
	}{
		{"sequential", 1, 7},
		{"multiple workers", 3, 17},
		{"default workers", 0, DefaultWorkers + 3},
		{"more workers than jobs", 20, 7},
		{"single job", 4, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			visits := make([]atomic.Int32, tc.count)
			err := ForEach(t.Context(), tc.workers, tc.count,
				func(_ context.Context, i int) error {
					if i < 0 || i >= len(visits) {
						return fmt.Errorf("unexpected job index %d", i)
					}
					visits[i].Add(1)
					return nil
				})
			if err != nil {
				t.Fatal(err)
			}
			for i := range visits {
				if got := visits[i].Load(); got != 1 {
					t.Errorf("job %d executed %d times, want exactly once", i, got)
				}
			}
		})
	}
}

func TestForEachRespectsWorkerLimit(t *testing.T) {
	const workers, jobs = 2, 6
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	started := make(chan struct{}, jobs)
	release := make(chan struct{})
	done := make(chan error, 1)
	var active, completed atomic.Int32

	go func() {
		done <- ForEach(ctx, workers, jobs, func(ctx context.Context, _ int) error {
			n := active.Add(1)
			defer active.Add(-1)
			if n > workers {
				return fmt.Errorf("%d active callbacks, limit is %d", n, workers)
			}
			select {
			case started <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case <-release:
				completed.Add(1)
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()

	// Hold the first two callbacks open so their overlap is established.
	for range workers {
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("ForEach returned before workers were released: %v", err)
		case <-ctx.Done():
			t.Fatal("timed out waiting for workers to start")
		}
	}

	// A short observation window checks that queued work stays blocked.
	select {
	case <-started:
		t.Fatal("another callback started while both workers were occupied")
	case err := <-done:
		t.Fatalf("ForEach returned before callbacks were released: %v", err)
	case <-time.After(25 * time.Millisecond):
	case <-ctx.Done():
		t.Fatal("timed out while checking the worker limit")
	}
	close(release)

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for all jobs to finish")
	}
	if got := completed.Load(); got != jobs {
		t.Errorf("completed %d jobs, want %d", got, jobs)
	}
	if got := active.Load(); got != 0 {
		t.Errorf("ForEach returned with %d callbacks still active", got)
	}
}

func TestForEachEmpty(t *testing.T) {
	if err := ForEach(context.Background(), 10, 0, func(context.Context, int) error {
		t.Fatal("fn should not run")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestForEachNegativeCount(t *testing.T) {
	if err := ForEach(context.Background(), 10, -1, func(context.Context, int) error {
		t.Fatal("fn should not run")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
