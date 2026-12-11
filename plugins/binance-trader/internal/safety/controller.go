// Package safety persists and operates the trading kill switch independently
// from the exchange adapter and Agent-facing transport.
package safety

import (
	"context"
	"errors"
	"strings"
	"sync"

	"binance_trader/internal/risk"
)

type State struct {
	Killed bool   `json:"killed"`
	Reason string `json:"reason,omitempty"`
}

type Store interface {
	LoadKillSwitch(context.Context) (State, error)
	SaveKillSwitch(context.Context, State) error
}

type Controller struct {
	mu     sync.Mutex
	engine *risk.Engine
	store  Store
	state  State
}

func New(ctx context.Context, engine *risk.Engine, store Store) (*Controller, error) {
	if engine == nil || store == nil {
		return nil, errors.New("risk engine and safety store are required")
	}
	state, err := store.LoadKillSwitch(ctx)
	if err != nil {
		return nil, err
	}
	if state.Killed {
		if err := engine.Kill(state.Reason); err != nil {
			return nil, err
		}
	}
	return &Controller{engine: engine, store: store, state: state}, nil
}

func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Controller) Kill(ctx context.Context, reason string) (State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reason = strings.TrimSpace(reason)
	if err := c.engine.Kill(reason); err != nil {
		return c.state, err
	}
	next := State{Killed: true, Reason: reason}
	if err := c.store.SaveKillSwitch(ctx, next); err != nil {
		return c.state, err
	}
	c.state = next
	return c.state, nil
}

func (c *Controller) Reset(ctx context.Context, operatorConfirmed bool) (State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !operatorConfirmed {
		return c.state, errors.New("operator confirmation required")
	}
	if err := c.store.SaveKillSwitch(ctx, State{}); err != nil {
		return c.state, err
	}
	if err := c.engine.Reset(true); err != nil {
		return c.state, err
	}
	c.state = State{}
	return c.state, nil
}
