package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"binance_trader/internal/authorization"
	"binance_trader/internal/binance"
	"binance_trader/internal/jobs"
	storage "binance_trader/internal/storage/sqlite"
	"binance_trader/internal/streamhealth"
	tradingruntime "binance_trader/internal/trading"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const version = "0.1.1"

func main() {
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		fmt.Fprintln(os.Stderr, "usage: binance-trader [serve]")
		os.Exit(2)
	}
	instanceID := os.Getenv("SYNTROPY_PLUGIN_INSTANCE_ID")
	if instanceID == "" {
		instanceID = "development"
	}
	server, err := pluginruntime.New(pluginruntime.Metadata{PluginID: "syntropy.binance-trader", Version: version, InstanceID: instanceID})
	if err != nil {
		fatal(err)
	}
	baseURL := strings.TrimSpace(os.Getenv("SYNTROPY_BINANCE_BASE_URL"))
	if baseURL == "" {
		baseURL = binance.TestnetBaseURL
	}
	client, err := binance.NewOfficial(baseURL)
	if err != nil {
		fatal(err)
	}
	dataDirectory := strings.TrimSpace(os.Getenv("SYNTROPY_PLUGIN_DATA_DIR"))
	if dataDirectory == "" {
		dataDirectory = filepath.Join(".", ".binance-trader")
	}
	database, err := storage.Open(filepath.Join(dataDirectory, "binance.db"))
	if err != nil {
		fatal(err)
	}
	defer database.Close()
	databaseSchema, err := database.SchemaVersion(context.Background())
	if err != nil {
		fatal(err)
	}
	jobManager, err := jobs.NewPersistent(context.Background(), database, nil)
	if err != nil {
		fatal(err)
	}
	tradingEnabled, tradingMessage, userStream, err := configureTrading(context.Background(), server, database, baseURL, time.Now().UTC(), func(ctx context.Context, credentials binance.Credentials, lease binance.StreamLease) (io.Closer, error) {
		return binance.StartUserStream(ctx, credentials, lease)
	})
	if err != nil {
		fatal(err)
	}
	if userStream != nil {
		defer userStream.Close()
	}
	server.Handle("binance.status", func(context.Context, json.RawMessage) (any, error) {
		return map[string]any{
			"environment":    environmentName(baseURL),
			"tradingEnabled": tradingEnabled,
			"marketData":     true,
			"databaseSchema": databaseSchema,
			"message":        tradingMessage,
		}, nil
	})
	server.Handle("binance.ping", func(ctx context.Context, _ json.RawMessage) (any, error) {
		if err := client.Ping(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "environment": environmentName(baseURL)}, nil
	})
	server.Handle("binance.ticker_price", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var request struct {
			Symbol string `json:"symbol"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("decode ticker request: %w", err)
		}
		return client.TickerPrice(ctx, request.Symbol)
	})
	server.Handle("binance.backtest_start", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var request struct {
			Symbol string    `json:"symbol"`
			Prices []float64 `json:"prices"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("decode backtest request: %w", err)
		}
		request.Symbol = strings.ToUpper(strings.TrimSpace(request.Symbol))
		if request.Symbol == "" || len(request.Prices) < 2 {
			return nil, fmt.Errorf("backtest requires symbol and at least two prices")
		}
		for _, price := range request.Prices {
			if price <= 0 {
				return nil, fmt.Errorf("backtest prices must be positive")
			}
		}
		job, err := jobManager.Start(ctx, "backtest", func(context.Context) (any, error) {
			first := request.Prices[0]
			last := request.Prices[len(request.Prices)-1]
			return map[string]any{"symbol": request.Symbol, "observations": len(request.Prices), "returnPct": (last/first - 1) * 100}, nil
		})
		if err != nil {
			return nil, err
		}
		return job, nil
	})
	server.Handle("binance.job_get", func(_ context.Context, raw json.RawMessage) (any, error) {
		var request struct {
			JobID string `json:"jobId"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("decode job request: %w", err)
		}
		return jobManager.Get(strings.TrimSpace(request.JobID))
	})
	if err := server.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fatal(err)
	}
}

type userStreamStarter func(context.Context, binance.Credentials, binance.StreamLease) (io.Closer, error)

func configureTrading(ctx context.Context, server *pluginruntime.Server, database *storage.Store, baseURL string, now time.Time, startStream userStreamStarter) (bool, string, io.Closer, error) {
	grantPath := strings.TrimSpace(os.Getenv("SYNTROPY_PLUGIN_SECRET_TRADING_AUTHORIZATION_FILE"))
	credentialPath := strings.TrimSpace(os.Getenv("SYNTROPY_PLUGIN_SECRET_BINANCE_FILE"))
	if grantPath == "" && credentialPath == "" {
		return false, "Public market data is enabled; authenticated trading requires projected authorization and credential files", nil, nil
	}
	if grantPath == "" || credentialPath == "" {
		return false, "", nil, fmt.Errorf("authenticated trading requires both authorization and Binance credential files")
	}
	if environmentName(baseURL) != "spot-testnet" {
		return false, "", nil, fmt.Errorf("authenticated trading is restricted to Binance Spot Testnet")
	}
	grant, err := authorization.Load(grantPath, now)
	if err != nil {
		return false, "", nil, fmt.Errorf("load trading authorization: %w", err)
	}
	credentials, err := binance.LoadCredentials(credentialPath)
	if err != nil {
		return false, "", nil, fmt.Errorf("load Binance credentials: %w", err)
	}
	exchange, err := binance.NewTradingClient(baseURL, credentials)
	if err != nil {
		return false, "", nil, err
	}
	lease, err := streamhealth.New(45 * time.Second)
	if err != nil {
		return false, "", nil, err
	}
	userStream, err := startStream(ctx, credentials, lease)
	if err != nil {
		return false, "", nil, fmt.Errorf("start Binance user-data stream: %w", err)
	}
	service, err := tradingruntime.NewWithStreamGate(ctx, grant, exchange, database, lease)
	if err != nil {
		_ = userStream.Close()
		return false, "", nil, fmt.Errorf("initialize trading service: %w", err)
	}
	service.Register(func(method string, handler func(context.Context, json.RawMessage) (any, error)) {
		server.Handle(method, pluginruntime.Handler(handler))
	})
	loopContext, cancelLoop := context.WithCancel(ctx)
	go service.RunReconcileUnknown(loopContext, 30*time.Second)
	return true, "Authenticated Spot Testnet trading is enabled under the active grant, account-stream freshness gate, and risk limits", &tradingCloser{Closer: userStream, cancel: cancelLoop}, nil
}

type tradingCloser struct {
	io.Closer
	cancel context.CancelFunc
}

func (c *tradingCloser) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	if c.Closer != nil {
		return c.Closer.Close()
	}
	return nil
}

func fatal(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }

func environmentName(baseURL string) string {
	if strings.TrimRight(baseURL, "/") == binance.ProductionBaseURL {
		return "production"
	}
	if strings.TrimRight(baseURL, "/") == binance.TestnetBaseURL {
		return "spot-testnet"
	}
	return "custom"
}
