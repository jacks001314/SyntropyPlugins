package streamhealth

import (
	"strings"
	"testing"
	"time"
)

func TestLeaseFailsClosedAcrossDisconnectAndStaleness(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	lease, err := New(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease.now = func() time.Time { return now }
	if err := lease.Ready(); err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("initial state: %v", err)
	}
	lease.Observe(now.Add(-30 * time.Second))
	if err := lease.Ready(); err != nil {
		t.Fatalf("fresh stream: %v", err)
	}
	lease.Observe(now.Add(-2 * time.Minute))
	if err := lease.Ready(); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale stream: %v", err)
	}
	lease.Observe(now)
	lease.Disconnect()
	if err := lease.Ready(); err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("disconnected stream: %v", err)
	}
}
