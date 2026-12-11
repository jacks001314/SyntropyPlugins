// Package binance is the exchange boundary used by the reference plugin.
// Public market-data calls are isolated here so the runtime and agent-facing
// methods do not depend on a particular generated connector implementation.
package binance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	ProductionBaseURL = "https://api.binance.com"
	TestnetBaseURL    = "https://testnet.binance.vision"
	maxResponseBytes  = 1 << 20
)

var symbolPattern = regexp.MustCompile(`^[A-Z0-9]{2,20}$`)

type Client struct {
	baseURL *url.URL
	http    *http.Client
}

var _ MarketData = (*Client)(nil)

type TickerPrice struct {
	Symbol string `json:"symbol"`
	Price  string `json:"price"`
}

func New(baseURL string, httpClient *http.Client) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid Binance base URL")
	}
	if parsed.Scheme != "https" && parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost" {
		return nil, errors.New("Binance base URL must use HTTPS")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{baseURL: parsed, http: httpClient}, nil
}

func (c *Client) Ping(ctx context.Context) error {
	return c.get(ctx, "/api/v3/ping", nil, &struct{}{})
}

func (c *Client) TickerPrice(ctx context.Context, symbol string) (TickerPrice, error) {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if !symbolPattern.MatchString(symbol) {
		return TickerPrice{}, errors.New("symbol must contain 2-20 uppercase letters or digits")
	}
	var ticker TickerPrice
	if err := c.get(ctx, "/api/v3/ticker/price", url.Values{"symbol": {symbol}}, &ticker); err != nil {
		return TickerPrice{}, err
	}
	if ticker.Symbol != symbol || strings.TrimSpace(ticker.Price) == "" {
		return TickerPrice{}, errors.New("Binance returned an invalid ticker response")
	}
	return ticker, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, result any) error {
	endpoint := *c.baseURL
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + path
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "syntropy-binance-trader/0.1")
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("call Binance: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read Binance response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return errors.New("Binance response exceeds size limit")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Binance HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, result); err != nil {
		return fmt.Errorf("decode Binance response: %w", err)
	}
	return nil
}
