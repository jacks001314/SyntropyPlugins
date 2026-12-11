// Package oms turns risk-approved intents into idempotent exchange operations.
package oms

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"binance_trader/internal/risk"
)

type OrderState string

const (
	Pending  OrderState = "PENDING"
	Accepted OrderState = "ACCEPTED"
	Unknown  OrderState = "UNKNOWN"
	Rejected OrderState = "REJECTED"
)

type Order struct {
	IdempotencyKey string
	ExchangeID     string
	Intent         risk.Intent
	State          OrderState
	Reason         string
	UpdatedAt      time.Time
}

type Exchange interface {
	Place(context.Context, risk.Intent) (string, error)
	Lookup(context.Context, string, string) (string, bool, error)
}

// ReconcileUnknown closes an ambiguous network outcome by querying the
// exchange with the original idempotency/client-order key. It never submits a
// second order.
func (s *Service) ReconcileUnknown(ctx context.Context, key string) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, err := s.store.Get(ctx, strings.TrimSpace(key))
	if err != nil {
		return Order{}, err
	}
	if order.State != Unknown {
		return order, nil
	}
	exchangeID, found, lookupErr := s.exchange.Lookup(ctx, order.Intent.Symbol, order.IdempotencyKey)
	order.UpdatedAt = s.now().UTC()
	switch {
	case lookupErr != nil:
		order.Reason = "reconcile: " + lookupErr.Error()
	case found:
		order.State = Accepted
		order.ExchangeID = exchangeID
		order.Reason = ""
	default:
		order.Reason = "reconcile: order not found; automatic retry forbidden"
	}
	if err := s.store.Update(ctx, order); err != nil {
		return Order{}, err
	}
	return order, lookupErr
}

type Store interface {
	Get(context.Context, string) (Order, error)
	Create(context.Context, Order) error
	Update(context.Context, Order) error
	ListUnknown(context.Context) ([]Order, error)
	HasUnknown(context.Context) (bool, error)
}

var ErrNotFound = errors.New("order not found")

type Service struct {
	mu       sync.Mutex
	risk     *risk.Engine
	exchange Exchange
	store    Store
	now      func() time.Time
}

func New(engine *risk.Engine, exchange Exchange, store Store) (*Service, error) {
	if engine == nil || exchange == nil || store == nil {
		return nil, errors.New("risk engine, exchange and order store are required")
	}
	return &Service{risk: engine, exchange: exchange, store: store, now: time.Now}, nil
}

func (s *Service) Submit(ctx context.Context, intent risk.Intent, state risk.State) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimSpace(intent.IdempotencyKey)
	if existing, err := s.store.Get(ctx, key); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Order{}, err
	}
	unresolved, err := s.store.HasUnknown(ctx)
	if err != nil {
		return Order{}, err
	}
	if unresolved {
		order := Order{IdempotencyKey: key, Intent: intent, State: Rejected, Reason: "unresolved_order_reconciliation", UpdatedAt: s.now().UTC()}
		if err := s.store.Create(ctx, order); err != nil {
			return Order{}, err
		}
		return order, nil
	}
	decision := s.risk.Evaluate(intent, state)
	order := Order{IdempotencyKey: key, Intent: intent, State: Rejected, Reason: decision.Reason, UpdatedAt: s.now().UTC()}
	if !decision.Approved {
		if err := s.store.Create(ctx, order); err != nil {
			return Order{}, err
		}
		return order, nil
	}
	order.State = Pending
	order.Reason = ""
	if err := s.store.Create(ctx, order); err != nil {
		return Order{}, err
	}
	exchangeID, err := s.exchange.Place(ctx, intent)
	order.UpdatedAt = s.now().UTC()
	if err != nil {
		order.State = Unknown
		order.Reason = err.Error()
	} else {
		order.State = Accepted
		order.ExchangeID = exchangeID
	}
	if updateErr := s.store.Update(ctx, order); updateErr != nil {
		return Order{}, updateErr
	}
	return order, err
}

// ReconcileAllUnknown retries lookup for every ambiguous order. It never
// resubmits an order and keeps unresolved records in UNKNOWN.
func (s *Service) ReconcileAllUnknown(ctx context.Context) ([]Order, error) {
	s.mu.Lock()
	orders, err := s.store.ListUnknown(ctx)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	resolved := make([]Order, 0, len(orders))
	var failures []error
	for _, order := range orders {
		reconciled, reconcileErr := s.ReconcileUnknown(ctx, order.IdempotencyKey)
		if reconciled.IdempotencyKey != "" {
			resolved = append(resolved, reconciled)
		}
		if reconcileErr != nil {
			failures = append(failures, reconcileErr)
		}
	}
	return resolved, errors.Join(failures...)
}

type MemoryStore struct {
	mu     sync.RWMutex
	orders map[string]Order
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{orders: map[string]Order{}} }
func (s *MemoryStore) Get(_ context.Context, key string) (Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	order, ok := s.orders[key]
	if !ok {
		return Order{}, ErrNotFound
	}
	return order, nil
}
func (s *MemoryStore) Create(_ context.Context, order Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orders[order.IdempotencyKey]; ok {
		return errors.New("order already exists")
	}
	s.orders[order.IdempotencyKey] = order
	return nil
}
func (s *MemoryStore) Update(_ context.Context, order Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orders[order.IdempotencyKey]; !ok {
		return ErrNotFound
	}
	s.orders[order.IdempotencyKey] = order
	return nil
}
func (s *MemoryStore) ListUnknown(_ context.Context) ([]Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Order, 0)
	for _, order := range s.orders {
		if order.State == Unknown {
			result = append(result, order)
		}
	}
	return result, nil
}
func (s *MemoryStore) HasUnknown(_ context.Context) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, order := range s.orders {
		if order.State == Unknown {
			return true, nil
		}
	}
	return false, nil
}
