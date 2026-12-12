package binance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPingAndTickerPrice(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" {
			t.Error("missing JSON accept header")
		}
		switch r.URL.Path {
		case "/api/v3/ping":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v3/ticker/price":
			if r.URL.Query().Get("symbol") != "BTCUSDT" {
				t.Errorf("unexpected symbol %q", r.URL.Query().Get("symbol"))
			}
			_, _ = w.Write([]byte(`{"symbol":"BTCUSDT","price":"91234.56000000"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := New(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	ticker, err := client.TickerPrice(context.Background(), " btcusdt ")
	if err != nil {
		t.Fatal(err)
	}
	if ticker.Symbol != "BTCUSDT" || ticker.Price != "91234.56000000" {
		t.Fatalf("unexpected ticker: %#v", ticker)
	}
}

func TestRejectsInvalidInputsAndResponses(t *testing.T) {
	if _, err := New("http://example.com", nil); err == nil {
		t.Fatal("expected insecure URL rejection")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"code":-1121,"msg":"Invalid symbol."}`, http.StatusBadRequest)
	}))
	defer server.Close()
	client, _ := New(server.URL, server.Client())
	if _, err := client.TickerPrice(context.Background(), "BTC/USDT"); err == nil {
		t.Fatal("expected invalid symbol rejection")
	}
	if _, err := client.TickerPrice(context.Background(), "BTCUSDT"); err == nil || !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("unexpected API error: %v", err)
	}
}

func TestResponseLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBytes+1)))
	}))
	defer server.Close()
	client, _ := New(server.URL, server.Client())
	if err := client.Ping(context.Background()); err == nil {
		t.Fatal("expected oversized response rejection")
	}
}
