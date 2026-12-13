package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"binance_trader/internal/binance"
	storage "binance_trader/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

func TestVersionIsPinned(t *testing.T) {
	if version != "0.1.1" {
		t.Fatalf("unexpected version %q", version)
	}
}

func TestTradingMethodsRequireBothProjectedSecretFiles(t *testing.T) {
	database, err := storage.Open(filepath.Join(t.TempDir(), "binance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	newServer := func() *pluginruntime.Server {
		server, err := pluginruntime.New(pluginruntime.Metadata{PluginID: "syntropy.binance-trader", Version: version, InstanceID: "test"})
		if err != nil {
			t.Fatal(err)
		}
		return server
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	starter := func(context.Context, binance.Credentials, binance.StreamLease) (io.Closer, error) {
		return io.NopCloser(nilReader{}), nil
	}
	if enabled, _, closer, err := configureTrading(context.Background(), newServer(), database, "https://testnet.binance.vision", now, starter); err != nil || enabled || closer != nil {
		t.Fatalf("default trading: enabled=%v err=%v", enabled, err)
	}
	grantPath := filepath.Join(t.TempDir(), "grant.json")
	credentialPath := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(grantPath, []byte(`{"environment":"spot-testnet","accountId":"test","allowedSymbols":["BTCUSDT"],"maxOrderUsd":100,"maxPositionUsd":200,"maxDailyLossUsd":50,"expiresAt":"2026-12-01T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credentialPath, []byte(`{"apiKey":"test-key","apiSecret":"test-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYNTROPY_PLUGIN_SECRET_TRADING_AUTHORIZATION_FILE", grantPath)
	if _, _, _, err := configureTrading(context.Background(), newServer(), database, "https://testnet.binance.vision", now, starter); err == nil {
		t.Fatal("trading accepted without credential file")
	}
	t.Setenv("SYNTROPY_PLUGIN_SECRET_BINANCE_FILE", credentialPath)
	if enabled, _, closer, err := configureTrading(context.Background(), newServer(), database, "https://testnet.binance.vision", now, starter); err != nil || !enabled || closer == nil {
		t.Fatalf("authorized trading: enabled=%v err=%v", enabled, err)
	} else if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := configureTrading(context.Background(), newServer(), database, "https://api.binance.com", now, starter); err == nil {
		t.Fatal("production trading accepted")
	}
}

type nilReader struct{}

func (nilReader) Read([]byte) (int, error) { return 0, io.EOF }
