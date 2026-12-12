package binance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOfficialConnectorAdapter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v3/ping":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v3/ticker/price":
			if r.URL.Query().Get("symbol") != "BTCUSDT" {
				t.Errorf("unexpected symbol: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"symbol":"BTCUSDT","price":"91234.56000000"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewOfficial(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	ticker, err := client.TickerPrice(context.Background(), "btcusdt")
	if err != nil {
		t.Fatal(err)
	}
	if ticker.Symbol != "BTCUSDT" || ticker.Price != "91234.56000000" {
		t.Fatalf("unexpected ticker: %#v", ticker)
	}
}
