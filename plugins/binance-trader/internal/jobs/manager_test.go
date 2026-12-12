package jobs

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

type memoryJobStore struct {
	mu   sync.Mutex
	jobs map[string]Job
	err  error
}

func (s *memoryJobStore) ListJobs(context.Context) ([]Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	var result []Job
	for _, job := range s.jobs {
		result = append(result, job)
	}
	return result, nil
}
func (s *memoryJobStore) SaveJob(_ context.Context, job Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if s.jobs == nil {
		s.jobs = map[string]Job{}
	}
	s.jobs[job.ID] = job
	return nil
}

type events struct {
	mu    sync.Mutex
	items []Event
}

func (e *events) Publish(event Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.items = append(e.items, event)
}
func (e *events) Snapshot() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Event(nil), e.items...)
}

func TestAsyncJobLifecycleAndResourceURI(t *testing.T) {
	sink := &events{}
	manager := New(sink)
	release := make(chan struct{})
	job, err := manager.Start(context.Background(), "backtest", func(context.Context) (any, error) { <-release; return map[string]any{"trades": 3}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if job.State != Queued || job.ResourceURI != "plugin://syntropy.binance-trader/jobs/"+job.ID {
		t.Fatalf("job: %#v", job)
	}
	close(release)
	completed := waitState(t, manager, job.ID, Succeeded)
	result := completed.Result.(map[string]any)
	if result["trades"] != 3 {
		t.Fatalf("result: %#v", result)
	}
	events := sink.Snapshot()
	if len(events) < 3 || events[len(events)-1].State != Succeeded {
		t.Fatalf("events: %#v", events)
	}
}

func TestCancellation(t *testing.T) {
	manager := New(nil)
	job, _ := manager.Start(context.Background(), "backtest", func(ctx context.Context) (any, error) { <-ctx.Done(); return nil, ctx.Err() })
	if err := manager.Cancel(job.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, manager, job.ID, Cancelled)
}

func TestPersistentJobsRecoverTerminalAndFailInterrupted(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := &memoryJobStore{jobs: map[string]Job{
		"job-4": {ID: "job-4", Kind: "backtest", ResourceURI: "plugin://syntropy.binance-trader/jobs/job-4", State: Succeeded, Result: map[string]any{"ok": true}, CreatedAt: now, UpdatedAt: now},
		"job-7": {ID: "job-7", Kind: "backtest", ResourceURI: "plugin://syntropy.binance-trader/jobs/job-7", State: Running, CreatedAt: now, UpdatedAt: now},
	}}
	manager, err := NewPersistent(ctx, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	completed, _ := manager.Get("job-4")
	if completed.State != Succeeded {
		t.Fatalf("completed job changed: %#v", completed)
	}
	interrupted, _ := manager.Get("job-7")
	if interrupted.State != Failed || interrupted.Error != "plugin restarted before job completed" {
		t.Fatalf("interrupted job: %#v", interrupted)
	}
	started, err := manager.Start(ctx, "backtest", func(context.Context) (any, error) { return nil, nil })
	if err != nil || started.ID != "job-8" {
		t.Fatalf("sequence recovery: %#v, %v", started, err)
	}
}

func TestPersistentStartFailsWhenQueueCannotBeSaved(t *testing.T) {
	store := &memoryJobStore{jobs: map[string]Job{}}
	manager, err := NewPersistent(context.Background(), store, nil)
	if err != nil {
		t.Fatal(err)
	}
	store.err = fmt.Errorf("disk unavailable")
	if _, err := manager.Start(context.Background(), "backtest", func(context.Context) (any, error) { return nil, nil }); err == nil {
		t.Fatal("unpersisted job started")
	}
}

func waitState(t *testing.T, manager *Manager, id string, want State) Job {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job, err := manager.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if job.State == want {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("job %s did not reach %s", id, want)
	return Job{}
}
