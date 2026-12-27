// Package jobs manages plugin-owned asynchronous work without waking Agents.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

type Job struct {
	ID, Kind, ResourceURI string
	State                 State
	Result                any
	Error                 string
	CreatedAt, UpdatedAt  time.Time
}
type Event struct {
	Type, JobID, ResourceURI string
	State                    State
	At                       time.Time
}
type EventSink interface{ Publish(Event) }
type Runner func(context.Context) (any, error)
type Store interface {
	ListJobs(context.Context) ([]Job, error)
	SaveJob(context.Context, Job) error
}

type managed struct {
	job    Job
	cancel context.CancelFunc
}
type Manager struct {
	mu    sync.RWMutex
	jobs  map[string]*managed
	sink  EventSink
	now   func() time.Time
	next  uint64
	store Store
}

func New(sink EventSink) *Manager {
	return &Manager{jobs: map[string]*managed{}, sink: sink, now: time.Now}
}

func NewPersistent(ctx context.Context, store Store, sink EventSink) (*Manager, error) {
	if store == nil {
		return nil, errors.New("job store is required")
	}
	manager := &Manager{jobs: map[string]*managed{}, sink: sink, now: time.Now, store: store}
	loaded, err := store.ListJobs(ctx)
	if err != nil {
		return nil, err
	}
	for _, job := range loaded {
		if job.ID == "" {
			return nil, errors.New("persisted job id is required")
		}
		if job.State == Queued || job.State == Running {
			job.State = Failed
			job.Error = "plugin restarted before job completed"
			job.UpdatedAt = manager.now().UTC()
			if err := store.SaveJob(ctx, job); err != nil {
				return nil, err
			}
		}
		manager.jobs[job.ID] = &managed{job: job, cancel: func() {}}
		var sequence uint64
		if _, err := fmt.Sscanf(job.ID, "job-%d", &sequence); err == nil && sequence > manager.next {
			manager.next = sequence
		}
	}
	return manager, nil
}

func (m *Manager) Start(ctx context.Context, kind string, runner Runner) (Job, error) {
	if kind == "" || runner == nil {
		return Job{}, errors.New("job kind and runner are required")
	}
	m.mu.Lock()
	m.next++
	id := fmt.Sprintf("job-%d", m.next)
	now := m.now().UTC()
	job := Job{ID: id, Kind: kind, State: Queued, ResourceURI: "plugin://syntropy.binance-trader/jobs/" + id, CreatedAt: now, UpdatedAt: now}
	// A job owns its lifecycle; the RPC context that starts it ends with the
	// request response and must not cancel background work.
	jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	entry := &managed{job: job, cancel: cancel}
	m.jobs[id] = entry
	if m.store != nil {
		if err := m.store.SaveJob(ctx, job); err != nil {
			delete(m.jobs, id)
			m.mu.Unlock()
			cancel()
			return Job{}, fmt.Errorf("persist queued job: %w", err)
		}
	}
	m.mu.Unlock()
	m.publish(entry.job)
	go m.run(jobCtx, id, runner)
	return job, nil
}

func (m *Manager) run(ctx context.Context, id string, runner Runner) {
	m.transition(id, Running, nil, nil)
	result, err := runner(ctx)
	if errors.Is(ctx.Err(), context.Canceled) {
		m.transition(id, Cancelled, nil, ctx.Err())
		return
	}
	if err != nil {
		m.transition(id, Failed, nil, err)
		return
	}
	m.transition(id, Succeeded, result, nil)
}

func (m *Manager) Cancel(id string) error {
	m.mu.RLock()
	entry := m.jobs[id]
	m.mu.RUnlock()
	if entry == nil {
		return errors.New("job not found")
	}
	entry.cancel()
	return nil
}
func (m *Manager) Get(id string) (Job, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry := m.jobs[id]
	if entry == nil {
		return Job{}, errors.New("job not found")
	}
	return entry.job, nil
}

func (m *Manager) transition(id string, state State, result any, err error) {
	m.mu.Lock()
	entry := m.jobs[id]
	if entry == nil {
		m.mu.Unlock()
		return
	}
	entry.job.State = state
	entry.job.Result = result
	entry.job.UpdatedAt = m.now().UTC()
	if err != nil {
		entry.job.Error = err.Error()
	}
	job := entry.job
	store := m.store
	m.mu.Unlock()
	if store != nil {
		if persistErr := store.SaveJob(context.Background(), job); persistErr != nil {
			m.mu.Lock()
			if current := m.jobs[id]; current != nil {
				current.job.State = Failed
				current.job.Result = nil
				current.job.Error = "persist job state: " + persistErr.Error()
				current.job.UpdatedAt = m.now().UTC()
				job = current.job
			}
			m.mu.Unlock()
		}
	}
	m.publish(job)
}
func (m *Manager) publish(job Job) {
	if m.sink != nil {
		m.sink.Publish(Event{Type: "job.state.v1", JobID: job.ID, ResourceURI: job.ResourceURI, State: job.State, At: job.UpdatedAt})
	}
}
