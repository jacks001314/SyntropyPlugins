package binance

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"
)

type leaseSpy struct {
	mu           sync.Mutex
	observations int
	disconnected bool
}

func (l *leaseSpy) Observe(time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.observations++
	l.disconnected = false
}
func (l *leaseSpy) Disconnect() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.disconnected = true
}
func (l *leaseSpy) snapshot() (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.observations, l.disconnected
}

type closeSpy struct {
	mu     sync.Mutex
	closed bool
}

func (c *closeSpy) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func TestUserStreamRotatesAndIgnoresStaleCallbacks(t *testing.T) {
	lease := &leaseSpy{}
	var mu sync.Mutex
	var callbacks []func(bool)
	var connections []*closeSpy
	dial := func(_ context.Context, _ Credentials, callback func(bool)) (io.Closer, error) {
		mu.Lock()
		defer mu.Unlock()
		callbacks = append(callbacks, callback)
		connection := &closeSpy{}
		connections = append(connections, connection)
		return connection, nil
	}
	stream, err := startUserStream(context.Background(), Credentials{APIKey: "key", APISecret: "secret"}, lease, 5*time.Millisecond, time.Millisecond, dial)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(callbacks) >= 2
	})
	mu.Lock()
	stale := callbacks[0]
	first := connections[0]
	current := callbacks[len(callbacks)-1]
	mu.Unlock()
	before, _ := lease.snapshot()
	stale(false)
	after, _ := lease.snapshot()
	if after != before {
		t.Fatal("stale generation refreshed lease")
	}
	current(false)
	waitFor(t, func() bool { observations, _ := lease.snapshot(); return observations > after })
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	_, disconnected := lease.snapshot()
	first.mu.Lock()
	closed := first.closed
	first.mu.Unlock()
	if !closed || !disconnected {
		t.Fatalf("close: connection=%v lease=%v", closed, disconnected)
	}
}

func TestUserStreamTerminationFailsClosedAndReconnects(t *testing.T) {
	lease := &leaseSpy{}
	terminated := make(chan func(bool), 1)
	dials := 0
	var dialMu sync.Mutex
	dial := func(_ context.Context, _ Credentials, callback func(bool)) (io.Closer, error) {
		dialMu.Lock()
		defer dialMu.Unlock()
		dials++
		if dials == 1 {
			terminated <- callback
		}
		return &closeSpy{}, nil
	}
	stream, err := startUserStream(context.Background(), Credentials{APIKey: "key", APISecret: "secret"}, lease, time.Hour, time.Millisecond, dial)
	if err != nil {
		t.Fatal(err)
	}
	callback := <-terminated
	callback(true)
	waitFor(t, func() bool {
		dialMu.Lock()
		defer dialMu.Unlock()
		return dials >= 2
	})
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not reached")
}
