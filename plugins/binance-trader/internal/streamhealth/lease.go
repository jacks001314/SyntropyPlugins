// Package streamhealth supplies a fail-closed freshness lease for authenticated
// account event streams. Transports refresh it; trading consumes its Gate.
package streamhealth

import (
	"errors"
	"sync"
	"time"
)

type Lease struct {
	mu        sync.RWMutex
	maxAge    time.Duration
	lastEvent time.Time
	connected bool
	now       func() time.Time
}

func New(maxAge time.Duration) (*Lease, error) {
	if maxAge <= 0 {
		return nil, errors.New("stream freshness duration must be positive")
	}
	return &Lease{maxAge: maxAge, now: time.Now}, nil
}

func (l *Lease) Observe(at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.connected = true
	l.lastEvent = at.UTC()
}

func (l *Lease) Disconnect() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.connected = false
}

func (l *Lease) Ready() error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if !l.connected || l.lastEvent.IsZero() {
		return errors.New("account event stream is disconnected")
	}
	age := l.now().UTC().Sub(l.lastEvent)
	if age < 0 || age > l.maxAge {
		return errors.New("account event stream is stale")
	}
	return nil
}
