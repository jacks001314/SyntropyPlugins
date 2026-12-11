package risk

import "testing"

func TestDeterministicRiskBoundariesAndKillSwitch(t *testing.T) {
	engine, err := New(Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 100, MaxPositionUSD: 250, MaxDailyLossUSD: 50})
	if err != nil {
		t.Fatal(err)
	}
	valid := Intent{IdempotencyKey: "intent-1", Symbol: "BTCUSDT", Side: Buy, NotionalUSD: 100}
	if decision := engine.Evaluate(valid, State{Reconciled: true}); !decision.Approved {
		t.Fatalf("valid intent rejected: %#v", decision)
	}
	cases := []struct {
		name   string
		intent Intent
		state  State
		reason string
	}{
		{"unreconciled", valid, State{}, "account_not_reconciled"},
		{"no idempotency", Intent{Symbol: "BTCUSDT", Side: Buy, NotionalUSD: 1}, State{Reconciled: true}, "idempotency_key_required"},
		{"symbol", Intent{IdempotencyKey: "x", Symbol: "ETHUSDT", Side: Buy, NotionalUSD: 1}, State{Reconciled: true}, "symbol_not_authorized"},
		{"order", Intent{IdempotencyKey: "x", Symbol: "BTCUSDT", Side: Buy, NotionalUSD: 101}, State{Reconciled: true}, "order_limit"},
		{"position", valid, State{Reconciled: true, PositionUSD: 200}, "position_limit"},
		{"loss", valid, State{Reconciled: true, DailyLossUSD: 50}, "daily_loss_limit"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := engine.Evaluate(test.intent, test.state); got.Approved || got.Reason != test.reason {
				t.Fatalf("got %#v", got)
			}
		})
	}
	if err := engine.Kill("operator"); err != nil {
		t.Fatal(err)
	}
	if decision := engine.Evaluate(valid, State{Reconciled: true}); decision.Approved || decision.Reason != "kill_switch:operator" {
		t.Fatalf("kill switch bypassed: %#v", decision)
	}
	if err := engine.Reset(false); err == nil {
		t.Fatal("reset without operator confirmation")
	}
	if err := engine.Reset(true); err != nil {
		t.Fatal(err)
	}
	if decision := engine.Evaluate(valid, State{Reconciled: true}); !decision.Approved {
		t.Fatalf("confirmed reset failed: %#v", decision)
	}
}
