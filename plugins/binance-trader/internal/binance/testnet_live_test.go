package binance

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"binance_trader/internal/risk"
)

func requireLiveTestnet(t *testing.T) {
	t.Helper()
	if os.Getenv("SYNTROPY_BINANCE_TESTNET_LIVE") != "1" {
		t.Skip("set SYNTROPY_BINANCE_TESTNET_LIVE=1 to exercise Binance Spot Testnet")
	}
}

func TestLiveBinanceSpotTestnetPublicMarketData(t *testing.T) {
	requireLiveTestnet(t)
	client, err := New(TestnetBaseURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	ticker, err := client.TickerPrice(ctx, "BTCUSDT")
	if err != nil {
		t.Fatal(err)
	}
	if ticker.Symbol != "BTCUSDT" || strings.TrimSpace(ticker.Price) == "" {
		t.Fatalf("unexpected Testnet ticker: %#v", ticker)
	}
}

func TestLiveBinanceSpotTestnetAuthenticatedOrderRoundTrip(t *testing.T) {
	requireLiveTestnet(t)
	apiKey := strings.TrimSpace(os.Getenv("SYNTROPY_BINANCE_TESTNET_API_KEY"))
	apiSecret := strings.TrimSpace(os.Getenv("SYNTROPY_BINANCE_TESTNET_API_SECRET"))
	if apiKey == "" || apiSecret == "" {
		t.Skip("SYNTROPY_BINANCE_TESTNET_API_KEY and SYNTROPY_BINANCE_TESTNET_API_SECRET are required")
	}
	symbol := strings.ToUpper(strings.TrimSpace(os.Getenv("SYNTROPY_BINANCE_TESTNET_SYMBOL")))
	if symbol == "" {
		symbol = "BTCUSDT"
	}
	notional := 10.0
	if raw := strings.TrimSpace(os.Getenv("SYNTROPY_BINANCE_TESTNET_ORDER_USD")); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || parsed <= 0 || parsed > 100 {
			t.Fatalf("SYNTROPY_BINANCE_TESTNET_ORDER_USD must be above zero and at most 100")
		}
		notional = parsed
	}
	client, err := NewTradingClient(TestnetBaseURL, Credentials{APIKey: apiKey, APISecret: apiSecret})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	account, err := client.AccountState(ctx, symbol)
	if err != nil {
		t.Fatal(err)
	}
	if !account.Reconciled || strings.TrimSpace(account.AccountID) == "" {
		t.Fatalf("Testnet account was not reconciled: %#v", account)
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	intent := risk.Intent{
		IdempotencyKey: "snp-" + hex.EncodeToString(random),
		Symbol:         symbol, Side: risk.Buy, NotionalUSD: notional,
	}
	exchangeID, err := client.Place(ctx, intent)
	if err != nil {
		t.Fatalf("place Testnet order: %v", err)
	}
	lookupID, found, err := client.Lookup(ctx, symbol, intent.IdempotencyKey)
	if err != nil {
		t.Fatalf("lookup Testnet order: %v", err)
	}
	if !found || lookupID != exchangeID || strings.TrimSpace(exchangeID) == "" {
		t.Fatalf("order round trip mismatch: exchangeId=%q lookupId=%q found=%v", exchangeID, lookupID, found)
	}
	fmt.Printf("verified Binance Spot Testnet order %s for %s with %.2f USDT\n", exchangeID, symbol, notional)
}
