package safety

import (
	"context"
	"sync"
	"testing"

	"binance_trader/internal/risk"
)

type memoryStore struct{ state State }

func (s *memoryStore) LoadKillSwitch(context.Context) (State, error) { return s.state, nil }
func (s *memoryStore) SaveKillSwitch(_ context.Context, state State) error {
	s.state = state
	return nil
}

func TestKillSwitchSurvivesControllerRestart(t *testing.T) {
	ctx := context.Background()
	store := &memoryStore{}
	engine := newEngine(t)
	controller, err := New(ctx, engine, store)
	if err != nil {
		t.Fatal(err)
	}
	if state, err := controller.Kill(ctx, "operator"); err != nil || !state.Killed {
		t.Fatalf("kill: %#v, %v", state, err)
	}
	restartedEngine := newEngine(t)
	restarted, err := New(ctx, restartedEngine, store)
	if err != nil || !restarted.State().Killed {
		t.Fatalf("restart: %#v, %v", restarted, err)
	}
	intent := risk.Intent{IdempotencyKey: "one", Symbol: "BTCUSDT", Side: risk.Buy, NotionalUSD: 1}
	if decision := restartedEngine.Evaluate(intent, risk.State{Reconciled: true}); decision.Approved || decision.Reason != "kill_switch:operator" {
		t.Fatalf("persisted kill switch bypassed: %#v", decision)
	}
	if _, err := restarted.Reset(ctx, false); err == nil {
		t.Fatal("reset without confirmation")
	}
	if state, err := restarted.Reset(ctx, true); err != nil || state.Killed {
		t.Fatalf("reset: %#v, %v", state, err)
	}
}

func TestConcurrentKillAndStateReadsAreSynchronized(t *testing.T) {
	controller, err := New(context.Background(), newEngine(t), &memoryStore{})
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	for index := 0; index < 32; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_ = controller.State()
			_, _ = controller.Kill(context.Background(), "concurrent")
		}()
	}
	wait.Wait()
	if !controller.State().Killed {
		t.Fatal("concurrent kill did not persist")
	}
}

func newEngine(t *testing.T) *risk.Engine {
	t.Helper()
	engine, err := risk.New(risk.Limits{AllowedSymbols: map[string]bool{"BTCUSDT": true}, MaxOrderUSD: 10, MaxPositionUSD: 20, MaxDailyLossUSD: 5})
	if err != nil {
		t.Fatal(err)
	}
	return engine
}
