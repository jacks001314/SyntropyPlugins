// Package trading composes authorization, exchange reconciliation, risk, OMS,
// persistence, and the Agent-facing method boundary.
package trading

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"binance_trader/internal/authorization"
	"binance_trader/internal/oms"
	"binance_trader/internal/risk"
	"binance_trader/internal/safety"
)

type Registrar func(string, func(context.Context, json.RawMessage) (any, error))

type AccountState interface {
	AccountState(context.Context, string) (risk.State, error)
}

type Exchange interface {
	oms.Exchange
	AccountState
}

type Service struct {
	mu        sync.Mutex
	oms       *oms.Service
	exchange  AccountState
	ledger    RiskLedger
	safety    *safety.Controller
	now       func() time.Time
	stream    StreamGate
	accountID string
	expiresAt time.Time
}

type RiskLedger interface {
	DailyRiskUSD(context.Context, time.Time) (float64, error)
}

type StreamGate interface{ Ready() error }

func New(ctx context.Context, grant authorization.Grant, exchange Exchange, store interface {
	oms.Store
	safety.Store
	RiskLedger
}) (*Service, error) {
	return NewWithStreamGate(ctx, grant, exchange, store, nil)
}

func NewWithStreamGate(ctx context.Context, grant authorization.Grant, exchange Exchange, store interface {
	oms.Store
	safety.Store
	RiskLedger
}, stream StreamGate) (*Service, error) {
	if exchange == nil || store == nil {
		return nil, errors.New("exchange and store are required")
	}
	allowed := make(map[string]bool, len(grant.AllowedSymbols))
	for _, symbol := range grant.AllowedSymbols {
		allowed[symbol] = true
	}
	engine, err := risk.New(risk.Limits{AllowedSymbols: allowed, MaxOrderUSD: grant.MaxOrderUSD, MaxPositionUSD: grant.MaxPositionUSD, MaxDailyLossUSD: grant.MaxDailyLossUSD})
	if err != nil {
		return nil, err
	}
	safetyController, err := safety.New(ctx, engine, store)
	if err != nil {
		return nil, err
	}
	orderService, err := oms.New(engine, exchange, store)
	if err != nil {
		return nil, err
	}
	return &Service{oms: orderService, exchange: exchange, ledger: store, safety: safetyController, now: time.Now, stream: stream, accountID: strings.TrimSpace(grant.AccountID), expiresAt: grant.ExpiresAt.UTC()}, nil
}

func (s *Service) Register(registrar Registrar) {
	registrar("binance.submit_order", s.submit)
	registrar("binance.reconcile_order", s.reconcile)
	registrar("binance.kill_switch", s.kill)
	registrar("binance.kill_switch_reset", s.reset)
}

func (s *Service) submit(ctx context.Context, raw json.RawMessage) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stream != nil {
		if err := s.stream.Ready(); err != nil {
			return nil, fmt.Errorf("account stream gate: %w", err)
		}
	}
	if !s.now().UTC().Before(s.expiresAt) {
		return nil, errors.New("trading authorization is expired")
	}
	var request struct {
		IdempotencyKey string    `json:"idempotencyKey"`
		Symbol         string    `json:"symbol"`
		Side           risk.Side `json:"side"`
		NotionalUSD    float64   `json:"notionalUsd"`
	}
	if err := decode(raw, &request); err != nil {
		return nil, fmt.Errorf("decode order request: %w", err)
	}
	request.Symbol = strings.ToUpper(strings.TrimSpace(request.Symbol))
	state, err := s.exchange.AccountState(ctx, request.Symbol)
	if err != nil {
		return nil, fmt.Errorf("reconcile account: %w", err)
	}
	if strings.TrimSpace(state.AccountID) == "" || state.AccountID != s.accountID {
		return nil, errors.New("Binance account does not match trading authorization")
	}
	state.DailyLossUSD, err = s.ledger.DailyRiskUSD(ctx, s.now().UTC())
	if err != nil {
		return nil, fmt.Errorf("reconcile daily risk budget: %w", err)
	}
	return s.oms.Submit(ctx, risk.Intent{IdempotencyKey: strings.TrimSpace(request.IdempotencyKey), Symbol: request.Symbol, Side: request.Side, NotionalUSD: request.NotionalUSD}, state)
}

// RunReconcileUnknown periodically closes ambiguous exchange outcomes without
// resubmitting orders. New submissions remain blocked while any order is UNKNOWN.
func (s *Service) RunReconcileUnknown(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			_, _ = s.oms.ReconcileAllUnknown(ctx)
			timer.Reset(interval)
		}
	}
}

func (s *Service) reconcile(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		IdempotencyKey string `json:"idempotencyKey"`
	}
	if err := decode(raw, &request); err != nil {
		return nil, fmt.Errorf("decode reconcile request: %w", err)
	}
	return s.oms.ReconcileUnknown(ctx, strings.TrimSpace(request.IdempotencyKey))
}

func (s *Service) kill(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Reason string `json:"reason"`
	}
	if err := decode(raw, &request); err != nil {
		return nil, fmt.Errorf("decode kill-switch request: %w", err)
	}
	return s.safety.Kill(ctx, request.Reason)
}

func (s *Service) reset(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		OperatorConfirmed bool `json:"operatorConfirmed"`
	}
	if err := decode(raw, &request); err != nil {
		return nil, fmt.Errorf("decode kill-switch reset request: %w", err)
	}
	return s.safety.Reset(ctx, request.OperatorConfirmed)
}

func decode(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
