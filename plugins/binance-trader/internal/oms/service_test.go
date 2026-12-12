package oms

import (
	"context"
	"errors"
	"sync"
	"testing"

	"binance_trader/internal/risk"
)

type exchangeStub struct {
	mu          sync.Mutex
	calls       int
	err         error
	lookupID    string
	lookupFound bool
	lookupErr   error
}

func (e *exchangeStub) Lookup(context.Context, string, string) (string, bool, error) {
	return e.lookupID, e.lookupFound, e.lookupErr
}

func (e *exchangeStub) Place(context.Context, risk.Intent) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	return "exchange-1", e.err
}

func TestIdempotentSubmissionAndRiskRejection(t *testing.T) {
	engine, _ := risk.New(risk.Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 100, MaxPositionUSD: 200, MaxDailyLossUSD: 50})
	exchange := &exchangeStub{}
	service, _ := New(engine, exchange, NewMemoryStore())
	intent := risk.Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}
	first, err := service.Submit(context.Background(), intent, risk.State{Reconciled: true})
	if err != nil || first.State != Accepted {
		t.Fatalf("first: %#v %v", first, err)
	}
	second, err := service.Submit(context.Background(), intent, risk.State{Reconciled: true})
	if err != nil || second.ExchangeID != first.ExchangeID || exchange.calls != 1 {
		t.Fatalf("duplicate: %#v calls=%d %v", second, exchange.calls, err)
	}
	rejected, _ := service.Submit(context.Background(), risk.Intent{IdempotencyKey: "intent-2", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 101}, risk.State{Reconciled: true})
	if rejected.State != Rejected || exchange.calls != 1 {
		t.Fatalf("risk bypass: %#v calls=%d", rejected, exchange.calls)
	}
}

func TestConcurrentDuplicateAndUnknownOutcome(t *testing.T) {
	engine, _ := risk.New(risk.Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 100, MaxPositionUSD: 200, MaxDailyLossUSD: 50})
	exchange := &exchangeStub{err: errors.New("request timeout")}
	service, _ := New(engine, exchange, NewMemoryStore())
	intent := risk.Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}
	var wait sync.WaitGroup
	results := make(chan Order, 20)
	for i := 0; i < 20; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			order, _ := service.Submit(context.Background(), intent, risk.State{Reconciled: true})
			results <- order
		}()
	}
	wait.Wait()
	close(results)
	for order := range results {
		if order.State != Unknown {
			t.Fatalf("timeout not preserved as unknown: %#v", order)
		}
	}
	if exchange.calls != 1 {
		t.Fatalf("duplicate side effects: %d", exchange.calls)
	}
}

func TestUnknownReconciliationNeverResubmits(t *testing.T) {
	engine, _ := risk.New(risk.Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 100, MaxPositionUSD: 200, MaxDailyLossUSD: 50})
	exchange := &exchangeStub{err: errors.New("timeout")}
	service, _ := New(engine, exchange, NewMemoryStore())
	intent := risk.Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}
	unknown, _ := service.Submit(context.Background(), intent, risk.State{Reconciled: true})
	if unknown.State != Unknown {
		t.Fatalf("submit: %#v", unknown)
	}
	exchange.lookupID = "exchange-99"
	exchange.lookupFound = true
	resolved, err := service.ReconcileUnknown(context.Background(), intent.IdempotencyKey)
	if err != nil || resolved.State != Accepted || resolved.ExchangeID != "exchange-99" {
		t.Fatalf("resolve: %#v %v", resolved, err)
	}
	if exchange.calls != 1 {
		t.Fatalf("reconcile resubmitted order: %d", exchange.calls)
	}
}

func TestUnknownOrderBlocksNewSubmissionsUntilLookupCloses(t *testing.T) {
	engine, _ := risk.New(risk.Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 100, MaxPositionUSD: 200, MaxDailyLossUSD: 50})
	exchange := &exchangeStub{err: errors.New("timeout")}
	service, _ := New(engine, exchange, NewMemoryStore())
	firstIntent := risk.Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}
	if order, _ := service.Submit(context.Background(), firstIntent, risk.State{Reconciled: true}); order.State != Unknown {
		t.Fatalf("first order: %#v", order)
	}
	blocked, err := service.Submit(context.Background(), risk.Intent{IdempotencyKey: "intent-2", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}, risk.State{Reconciled: true})
	if err != nil || blocked.State != Rejected || blocked.Reason != "unresolved_order_reconciliation" || exchange.calls != 1 {
		t.Fatalf("unknown order did not block new side effect: order=%#v calls=%d err=%v", blocked, exchange.calls, err)
	}
	exchange.lookupID = "exchange-1"
	exchange.lookupFound = true
	resolved, err := service.ReconcileAllUnknown(context.Background())
	if err != nil || len(resolved) != 1 || resolved[0].State != Accepted {
		t.Fatalf("reconcile all: %#v %v", resolved, err)
	}
	exchange.err = nil
	accepted, err := service.Submit(context.Background(), risk.Intent{IdempotencyKey: "intent-3", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}, risk.State{Reconciled: true})
	if err != nil || accepted.State != Accepted || exchange.calls != 2 {
		t.Fatalf("submission did not resume after reconciliation: %#v calls=%d err=%v", accepted, exchange.calls, err)
	}
}

func TestUnknownNotFoundRemainsUnknown(t *testing.T) {
	engine, _ := risk.New(risk.Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 100, MaxPositionUSD: 200, MaxDailyLossUSD: 50})
	exchange := &exchangeStub{err: errors.New("timeout")}
	service, _ := New(engine, exchange, NewMemoryStore())
	intent := risk.Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 10}
	_, _ = service.Submit(context.Background(), intent, risk.State{Reconciled: true})
	resolved, err := service.ReconcileUnknown(context.Background(), intent.IdempotencyKey)
	if err != nil || resolved.State != Unknown || resolved.Reason == "" {
		t.Fatalf("not found must stay unknown: %#v %v", resolved, err)
	}
	if exchange.calls != 1 {
		t.Fatal("unknown order was retried")
	}
}
