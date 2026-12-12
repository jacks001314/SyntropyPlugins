// Package risk is the deterministic, model-independent trading gate.
package risk

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

type Side string

const (
	Buy  Side = "BUY"
	Sell Side = "SELL"
)

type Intent struct {
	IdempotencyKey string
	Symbol         string
	Side           Side
	NotionalUSD    float64
}

type Limits struct {
	AllowedSymbols  map[string]bool
	MaxOrderUSD     float64
	MaxPositionUSD  float64
	MaxDailyLossUSD float64
}

type State struct {
	PositionUSD, DailyLossUSD float64
	Reconciled                bool
	AccountID                 string
}

type Decision struct {
	Approved bool
	Reason   string
}

type Engine struct {
	mu         sync.RWMutex
	limits     Limits
	killed     bool
	killReason string
}

func New(limits Limits) (*Engine, error) {
	if len(limits.AllowedSymbols) == 0 || limits.MaxOrderUSD <= 0 || limits.MaxPositionUSD <= 0 || limits.MaxDailyLossUSD <= 0 {
		return nil, errors.New("positive limits and allowed symbols are required")
	}
	copy := limits
	copy.AllowedSymbols = map[string]bool{}
	for symbol, allowed := range limits.AllowedSymbols {
		if allowed {
			copy.AllowedSymbols[strings.ToUpper(strings.TrimSpace(symbol))] = true
		}
	}
	return &Engine{limits: copy}, nil
}

func (e *Engine) Evaluate(intent Intent, state State) Decision {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.killed {
		return Decision{Reason: "kill_switch:" + e.killReason}
	}
	if !state.Reconciled {
		return Decision{Reason: "account_not_reconciled"}
	}
	if strings.TrimSpace(intent.IdempotencyKey) == "" {
		return Decision{Reason: "idempotency_key_required"}
	}
	symbol := strings.ToUpper(strings.TrimSpace(intent.Symbol))
	if !e.limits.AllowedSymbols[symbol] {
		return Decision{Reason: "symbol_not_authorized"}
	}
	if intent.Side != Buy && intent.Side != Sell {
		return Decision{Reason: "invalid_side"}
	}
	if intent.NotionalUSD <= 0 || intent.NotionalUSD > e.limits.MaxOrderUSD {
		return Decision{Reason: "order_limit"}
	}
	if state.DailyLossUSD >= e.limits.MaxDailyLossUSD {
		return Decision{Reason: "daily_loss_limit"}
	}
	projected := state.PositionUSD
	if intent.Side == Buy {
		projected += intent.NotionalUSD
	} else {
		projected -= intent.NotionalUSD
	}
	if projected > e.limits.MaxPositionUSD || projected < -e.limits.MaxPositionUSD {
		return Decision{Reason: "position_limit"}
	}
	return Decision{Approved: true, Reason: "approved"}
}

func (e *Engine) Kill(reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errors.New("kill switch reason is required")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.killed = true
	e.killReason = reason
	return nil
}

func (e *Engine) Reset(operatorConfirmed bool) error {
	if !operatorConfirmed {
		return fmt.Errorf("operator confirmation required")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.killed = false
	e.killReason = ""
	return nil
}
