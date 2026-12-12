package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"binance_trader/internal/jobs"
	"binance_trader/internal/oms"
	"binance_trader/internal/risk"
	"binance_trader/internal/safety"
)

func TestOrdersSurviveRestartAndSchemaIsVersioned(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binance.db")
	ctx := context.Background()
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	order := oms.Order{IdempotencyKey: "intent-1", ExchangeID: "exchange-1", Intent: risk.Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}, State: oms.Accepted, UpdatedAt: time.Unix(100, 123)}
	if err := first.Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	version, err := second.SchemaVersion(ctx)
	if err != nil || version != schemaVersion {
		t.Fatalf("schema: %d %v", version, err)
	}
	stored, err := second.Get(ctx, order.IdempotencyKey)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ExchangeID != order.ExchangeID || stored.State != oms.Accepted || stored.Intent.Symbol != "BTCUSDT" || !stored.UpdatedAt.Equal(order.UpdatedAt) {
		t.Fatalf("restart corrupted order: %#v", stored)
	}
}

func TestCreateIsUniqueAndUpdateRequiresExistingOrder(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "binance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	order := oms.Order{IdempotencyKey: "same", Intent: risk.Intent{IdempotencyKey: "same", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 1}, State: oms.Pending, UpdatedAt: time.Now()}
	if err := store.Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, order); err == nil {
		t.Fatal("duplicate idempotency key was accepted")
	}
	missing := order
	missing.IdempotencyKey = "missing"
	if err := store.Update(ctx, missing); err != oms.ErrNotFound {
		t.Fatalf("missing update: %v", err)
	}
}

func TestKillSwitchStateSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binance.db")
	ctx := context.Background()
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.SaveKillSwitch(ctx, safety.State{Killed: true, Reason: "operator"}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	state, err := second.LoadKillSwitch(ctx)
	if err != nil || !state.Killed || state.Reason != "operator" {
		t.Fatalf("kill switch: %#v, %v", state, err)
	}
}

func TestUnknownOrdersAreDurableAndDiscoverable(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "binance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	order := oms.Order{IdempotencyKey: "unknown", Intent: risk.Intent{IdempotencyKey: "unknown", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}, State: oms.Unknown, Reason: "timeout", UpdatedAt: time.Now().UTC()}
	if err := store.Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	unknown, err := store.ListUnknown(ctx)
	if err != nil || len(unknown) != 1 || unknown[0].IdempotencyKey != order.IdempotencyKey || unknown[0].Reason != "timeout" {
		t.Fatalf("unknown orders: %#v, %v", unknown, err)
	}
	if pending, err := store.HasUnknown(ctx); err != nil || !pending {
		t.Fatalf("has unknown: %v, %v", pending, err)
	}
	order.State = oms.Accepted
	if err := store.Update(ctx, order); err != nil {
		t.Fatal(err)
	}
	if pending, err := store.HasUnknown(ctx); err != nil || pending {
		t.Fatalf("resolved order still pending: %v, %v", pending, err)
	}
}

func TestDailyRiskCountsAcceptedAndUnknownConservatively(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "binance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for index, order := range []oms.Order{
		{IdempotencyKey: "accepted", Intent: risk.Intent{Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}, State: oms.Accepted, UpdatedAt: now},
		{IdempotencyKey: "unknown", Intent: risk.Intent{Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 20}, State: oms.Unknown, UpdatedAt: now},
		{IdempotencyKey: "rejected", Intent: risk.Intent{Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 100}, State: oms.Rejected, UpdatedAt: now},
	} {
		if err := store.Create(ctx, order); err != nil {
			t.Fatalf("create %d: %v", index, err)
		}
	}
	total, err := store.DailyRiskUSD(ctx, now)
	if err != nil || total != 30 {
		t.Fatalf("daily risk: %v, %v", total, err)
	}
}

func TestJobsSurviveRestartWithJSONResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binance.db")
	ctx := context.Background()
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	want := jobs.Job{ID: "job-9", Kind: "backtest", ResourceURI: "plugin://syntropy.binance-trader/jobs/job-9", State: jobs.Succeeded, Result: map[string]any{"returnPct": 10.0}, CreatedAt: now, UpdatedAt: now}
	if err := first.SaveJob(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	loaded, err := second.ListJobs(ctx)
	if err != nil || len(loaded) != 1 || loaded[0].ID != want.ID || loaded[0].State != jobs.Succeeded {
		t.Fatalf("loaded jobs: %#v, %v", loaded, err)
	}
	result, ok := loaded[0].Result.(map[string]any)
	if !ok || result["returnPct"] != 10.0 {
		t.Fatalf("result: %#v", loaded[0].Result)
	}
}
