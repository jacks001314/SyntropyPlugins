// Package authorization evaluates the explicit runtime grant required before
// authenticated trading methods are even registered.
package authorization

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

type Grant struct {
	Environment     string    `json:"environment"`
	AccountID       string    `json:"accountId"`
	AllowedSymbols  []string  `json:"allowedSymbols"`
	MaxOrderUSD     float64   `json:"maxOrderUsd"`
	MaxPositionUSD  float64   `json:"maxPositionUsd"`
	MaxDailyLossUSD float64   `json:"maxDailyLossUsd"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

func Load(path string, now time.Time) (Grant, error) {
	if strings.TrimSpace(path) == "" {
		return Grant{}, errors.New("trading authorization file is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Grant{}, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var grant Grant
	if err = decoder.Decode(&grant); err != nil {
		return Grant{}, err
	}
	if grant.Environment != "spot-testnet" {
		return Grant{}, errors.New("V1 trading authorization must target spot-testnet")
	}
	if strings.TrimSpace(grant.AccountID) == "" || len(grant.AllowedSymbols) == 0 || grant.MaxOrderUSD <= 0 || grant.MaxPositionUSD <= 0 || grant.MaxDailyLossUSD <= 0 {
		return Grant{}, errors.New("authorization account, symbols and positive risk limits are required")
	}
	if grant.ExpiresAt.IsZero() || !now.Before(grant.ExpiresAt) {
		return Grant{}, errors.New("trading authorization is expired")
	}
	seen := map[string]bool{}
	for index, symbol := range grant.AllowedSymbols {
		symbol = strings.ToUpper(strings.TrimSpace(symbol))
		if symbol == "" || seen[symbol] {
			return Grant{}, errors.New("authorization symbols must be unique and non-empty")
		}
		seen[symbol] = true
		grant.AllowedSymbols[index] = symbol
	}
	return grant, nil
}
