package trading

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"binance_trader/internal/authorization"
	"binance_trader/internal/oms"
	"binance_trader/internal/risk"
	"binance_trader/internal/safety"
)

type fakeExchange struct {
	state risk.State
	err   error
	calls int
}

func (f *fakeExchange) AccountState(context.Context, string) (risk.State, error) {
	return f.state, f.err
}
func (f *fakeExchange) Place(context.Context, risk.Intent) (string, error) {
	f.calls++
	return "exchange-1", f.err
}
func (f *fakeExchange) Lookup(context.Context, string, string) (string, bool, error) {
	return "exchange-1", true, nil
}

type memoryStore struct {
	*oms.MemoryStore
	kill      safety.State
	dailyRisk float64
}

func (m *memoryStore) DailyRiskUSD(context.Context, time.Time) (float64, error) {
	return m.dailyRisk, nil
}

func (m *memoryStore) LoadKillSwitch(context.Context) (safety.State, error) { return m.kill, nil }
func (m *memoryStore) SaveKillSwitch(_ context.Context, state safety.State) error {
	m.kill = state
	return nil
}

type registry map[string]func(context.Context, json.RawMessage) (any, error)

type streamGate struct{ err error }

func (g streamGate) Ready() error { return g.err }

func (r registry) Handle(name string, handler func(context.Context, json.RawMessage) (any, error)) {
	r[name] = handler
}

func TestAuthorizedTradingCompositionIsIdempotentAndFailClosed(t *testing.T) {
	ctx := context.Background()
	exchange := &fakeExchange{state: risk.State{Reconciled: true, PositionUSD: 10, AccountID: "test"}}
	store := &memoryStore{MemoryStore: oms.NewMemoryStore()}
	service, err := New(ctx, validGrant(), exchange, store)
	if err != nil {
		t.Fatal(err)
	}
	methods := registry{}
	service.Register(methods.Handle)
	for _, method := range []string{"binance.submit_order", "binance.reconcile_order", "binance.kill_switch", "binance.kill_switch_reset"} {
		if methods[method] == nil {
			t.Fatalf("missing %s", method)
		}
	}
	request := json.RawMessage(`{"idempotencyKey":"intent-1","symbol":"btcusdt","side":"BUY","notionalUsd":10}`)
	first, err := methods["binance.submit_order"](ctx, request)
	if err != nil || first.(oms.Order).State != oms.Accepted {
		t.Fatalf("submit: %#v, %v", first, err)
	}
	if _, err := methods["binance.submit_order"](ctx, request); err != nil || exchange.calls != 1 {
		t.Fatalf("idempotency bypassed: calls=%d, err=%v", exchange.calls, err)
	}
	exchange.err = errors.New("account unavailable")
	if _, err := methods["binance.submit_order"](ctx, json.RawMessage(`{"idempotencyKey":"intent-2","symbol":"BTCUSDT","side":"BUY","notionalUsd":10}`)); err == nil || exchange.calls != 1 {
		t.Fatalf("unreconciled account traded: calls=%d, err=%v", exchange.calls, err)
	}
}

func TestKillSwitchBlocksAndRequiresConfirmedReset(t *testing.T) {
	ctx := context.Background()
	exchange := &fakeExchange{state: risk.State{Reconciled: true, AccountID: "test"}}
	service, _ := New(ctx, validGrant(), exchange, &memoryStore{MemoryStore: oms.NewMemoryStore()})
	methods := registry{}
	service.Register(methods.Handle)
	if _, err := methods["binance.kill_switch"](ctx, json.RawMessage(`{"reason":"operator"}`)); err != nil {
		t.Fatal(err)
	}
	result, err := methods["binance.submit_order"](ctx, json.RawMessage(`{"idempotencyKey":"blocked","symbol":"BTCUSDT","side":"BUY","notionalUsd":10}`))
	if err != nil || result.(oms.Order).State != oms.Rejected || exchange.calls != 0 {
		t.Fatalf("kill switch bypass: %#v calls=%d err=%v", result, exchange.calls, err)
	}
	if _, err := methods["binance.kill_switch_reset"](ctx, json.RawMessage(`{"operatorConfirmed":false}`)); err == nil {
		t.Fatal("unconfirmed reset")
	}
}

func TestDailyRiskBudgetFailsClosed(t *testing.T) {
	ctx := context.Background()
	exchange := &fakeExchange{state: risk.State{Reconciled: true, AccountID: "test"}}
	store := &memoryStore{MemoryStore: oms.NewMemoryStore(), dailyRisk: 50}
	service, _ := New(ctx, validGrant(), exchange, store)
	methods := registry{}
	service.Register(methods.Handle)
	result, err := methods["binance.submit_order"](ctx, json.RawMessage(`{"idempotencyKey":"over-budget","symbol":"BTCUSDT","side":"BUY","notionalUsd":1}`))
	if err != nil || result.(oms.Order).State != oms.Rejected || result.(oms.Order).Reason != "daily_loss_limit" || exchange.calls != 0 {
		t.Fatalf("daily budget bypass: %#v calls=%d err=%v", result, exchange.calls, err)
	}
}

func TestDisconnectedAccountStreamBlocksBeforeExchange(t *testing.T) {
	ctx := context.Background()
	exchange := &fakeExchange{state: risk.State{Reconciled: true, AccountID: "test"}}
	store := &memoryStore{MemoryStore: oms.NewMemoryStore()}
	service, err := NewWithStreamGate(ctx, validGrant(), exchange, store, streamGate{err: errors.New("disconnected")})
	if err != nil {
		t.Fatal(err)
	}
	methods := registry{}
	service.Register(methods.Handle)
	if _, err := methods["binance.submit_order"](ctx, json.RawMessage(`{"idempotencyKey":"blocked","symbol":"BTCUSDT","side":"BUY","notionalUsd":1}`)); err == nil || exchange.calls != 0 {
		t.Fatalf("stream gate bypassed: calls=%d err=%v", exchange.calls, err)
	}
}

func TestAuthorizationExpiryAndAccountIdentityAreCheckedPerOrder(t *testing.T) {
	ctx := context.Background()
	exchange := &fakeExchange{state: risk.State{Reconciled: true, AccountID: "other"}}
	store := &memoryStore{MemoryStore: oms.NewMemoryStore()}
	service, err := New(ctx, validGrant(), exchange, store)
	if err != nil {
		t.Fatal(err)
	}
	methods := registry{}
	service.Register(methods.Handle)
	request := json.RawMessage(`{"idempotencyKey":"wrong-account","symbol":"BTCUSDT","side":"BUY","notionalUsd":1}`)
	if _, err := methods["binance.submit_order"](ctx, request); err == nil || exchange.calls != 0 {
		t.Fatalf("wrong account traded: calls=%d err=%v", exchange.calls, err)
	}
	exchange.state.AccountID = "test"
	service.now = func() time.Time { return service.expiresAt }
	if _, err := methods["binance.submit_order"](ctx, request); err == nil || exchange.calls != 0 {
		t.Fatalf("expired grant traded: calls=%d err=%v", exchange.calls, err)
	}
}

func validGrant() authorization.Grant {
	return authorization.Grant{Environment: "spot-testnet", AccountID: "test", AllowedSymbols: []string{"BTCUSDT"}, MaxOrderUSD: 100, MaxPositionUSD: 200, MaxDailyLossUSD: 50, ExpiresAt: time.Now().Add(time.Hour)}
}
