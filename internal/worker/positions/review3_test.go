package positions

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
)

type alwaysStale struct{}

func (alwaysStale) IsTripStillStale(context.Context, trip.StaleTrip, time.Duration) (bool, error) {
	return true, nil
}

type staleCheckFunc func(context.Context, trip.StaleTrip, time.Duration) (bool, error)

func (f staleCheckFunc) IsTripStillStale(ctx context.Context, t trip.StaleTrip, d time.Duration) (bool, error) {
	return f(ctx, t, d)
}

func TestScanSnapshotDoesNotPushAfterNewPosition(t *testing.T) {
	q, err := NewQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	selected := trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()}
	queryStarted := make(chan struct{})
	releaseQuery := make(chan struct{})
	repo := staleRepoFunc(func(context.Context, time.Duration) ([]trip.StaleTrip, error) {
		close(queryStarted)
		<-releaseQuery
		return []trip.StaleTrip{selected}, nil
	})
	scanner, err := NewScanner(repo, q, testLogger(), time.Second, time.Minute, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	scanDone := make(chan struct{})
	go func() { scanner.scan(context.Background()); close(scanDone) }()
	<-queryStarted
	// The save callback ran before the old query snapshot was enqueued.
	q.Cancel(selected.ID)
	close(releaseQuery)
	<-scanDone
	if q.Len() != 1 {
		t.Fatal("expected old snapshot in queue")
	}
	var sent atomic.Int32
	sender := fakePush(func(context.Context, uuid.UUID, uuid.UUID) error { sent.Add(1); return nil })
	checker := staleCheckFunc(func(context.Context, trip.StaleTrip, time.Duration) (bool, error) { return false, nil })
	pool, err := NewPool(q, sender, checker, testLogger(), 1, time.Minute, time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	q.Close()
	pool.Start(context.Background())
	pool.Wait()
	if sent.Load() != 0 {
		t.Fatal("fresh trip reached Push Service")
	}
}

func TestParentCancellationClosesQueueAndWorkers(t *testing.T) {
	q, err := NewQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	sender := fakePush(func(context.Context, uuid.UUID, uuid.UUID) error { return nil })
	pool, err := NewPool(q, sender, alwaysStale{}, testLogger(), 1, time.Minute, time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := NewScanner(staleRepoFunc(func(context.Context, time.Duration) ([]trip.StaleTrip, error) { return nil, nil }), q, testLogger(), time.Hour, time.Minute, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(scanner, q, pool)
	parent, cancel := context.WithCancel(context.Background())
	service.Start(parent)
	cancel()
	wait, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := pool.WaitContext(wait); err != nil {
		t.Fatalf("workers did not stop: %v", err)
	}
	if result := q.Enqueue(trip.StaleTrip{ID: uuid.New()}); result != Dropped {
		t.Fatalf("queue still open: %s", result)
	}
}

func TestShutdownReturnsWhenScannerIgnoresCancellation(t *testing.T) {
	q, err := NewQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	sender := fakePush(func(context.Context, uuid.UUID, uuid.UUID) error { return nil })
	pool, err := NewPool(q, sender, alwaysStale{}, testLogger(), 1, time.Minute, time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	scanner, err := NewScanner(staleRepoFunc(func(context.Context, time.Duration) ([]trip.StaleTrip, error) {
		close(entered)
		<-release
		return nil, nil
	}), q, testLogger(), time.Second, time.Minute, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	manual := &manualTicker{ticks: make(chan time.Time, 1), stopped: make(chan struct{})}
	scanner.newTicker = func(time.Duration) ticker { return manual }
	service := NewService(scanner, q, pool)
	service.Start(context.Background())
	manual.ticks <- time.Now()
	select {
	case <-entered:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("scan did not start")
	}
	deadline, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err = service.Shutdown(deadline)
	close(release)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown error = %v", err)
	}
	wait, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := pool.WaitContext(wait); err != nil {
		t.Fatalf("workers did not stop: %v", err)
	}
}

func TestSavedPositionCancelsRecheckBeforePush(t *testing.T) {
	q, err := NewQueue(1)
	if err != nil {
		t.Fatal(err)
	}
	selected := trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()}
	q.Enqueue(selected)
	started := make(chan struct{})
	var sent atomic.Int32
	checker := staleCheckFunc(func(ctx context.Context, _ trip.StaleTrip, _ time.Duration) (bool, error) {
		close(started)
		<-ctx.Done()
		return true, nil
	})
	sender := fakePush(func(context.Context, uuid.UUID, uuid.UUID) error { sent.Add(1); return nil })
	pool, err := NewPool(q, sender, checker, testLogger(), 1, time.Minute, time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	q.Close()
	pool.Start(context.Background())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("recheck did not start")
	}
	q.Cancel(selected.ID)
	wait, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := pool.WaitContext(wait); err != nil {
		t.Fatal(err)
	}
	if sent.Load() != 0 {
		t.Fatal("canceled trip reached Push Service")
	}
}
