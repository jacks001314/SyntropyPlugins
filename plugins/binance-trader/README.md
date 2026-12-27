# Binance autonomous trader reference plugin

This package is the Syntropy Plugin Platform v2 reference plugin for a
long-running app-style product. It exposes lifecycle health, public Spot REST
connectivity and conditionally registered authenticated Testnet trading. The
default endpoint is Binance Spot Testnet; production market data requires an
explicit base URL.

The UI is a standalone HTML app under `ui/index.html` / `ui/app.js`. It calls
`window.syntropyPluginApp.invoke` and never injects into a host dialog or task
conversation. Visible entry points cover status, ticker price, deterministic
backtests, Testnet MARKET orders, UNKNOWN order reconciliation and the kill
switch.

Run locally:

```text
go run ./cmd/binance-trader serve
```

The process writes one JSONL ready frame to stdout and accepts JSONL request
frames on stdin. `plugin.health`, `binance.status`, `binance.ping`,
`binance.ticker_price`, `binance.backtest_start`, `binance.job_get`, and
`plugin.shutdown` are available. Backtests return
`plugin://syntropy.binance-trader/jobs/<id>` resources. Set
`SYNTROPY_BINANCE_BASE_URL` to override the default
`https://testnet.binance.vision` endpoint.
The process owns a versioned SQLite database at
`$SYNTROPY_PLUGIN_DATA_DIR/binance.db`; callers never open it directly.

Build and verify the complete three-platform `.syp` from the repository root:

```text
node tools/plugins.mjs verify
node tools/plugins.mjs build
```

The release artifact is written to `dist/binance-trader-0.2.0.syp`.

Authenticated methods are registered only when the Node projects both
`TRADING_AUTHORIZATION` and `BINANCE` secret files. The former contains the
expiring Spot Testnet grant and risk limits; the latter contains `apiKey` and
`apiSecret`. With both valid, `binance.submit_order`,
`binance.reconcile_order`, `binance.kill_switch`, and
`binance.kill_switch_reset` become available. Production endpoints are always
rejected and secret values never enter the manifest or JSONL protocol. New
orders additionally require a fresh signed Binance User Data Stream lease;
subscription termination, staleness, or process shutdown closes that gate.

Ambiguous exchange outcomes are persisted as `UNKNOWN`. A background reconciler
queries them by the original client order ID, never resubmits them, and blocks
new orders until every ambiguous record is closed.

Real Testnet acceptance is opt-in. The public endpoint check is:

```text
SYNTROPY_BINANCE_TESTNET_LIVE=1 go test ./internal/binance -run TestLiveBinanceSpotTestnetPublicMarketData -v
```

The authenticated order round trip additionally requires a funded Spot Testnet
account. It submits one small MARKET order, then verifies it through the
client-order-ID lookup path:

```text
SYNTROPY_BINANCE_TESTNET_LIVE=1 SYNTROPY_BINANCE_TESTNET_API_KEY=... SYNTROPY_BINANCE_TESTNET_API_SECRET=... go test ./internal/binance -run TestLiveBinanceSpotTestnetAuthenticatedOrderRoundTrip -v
```

`SYNTROPY_BINANCE_TESTNET_ORDER_USD` defaults to `10` and is capped at `100`.
The test never prints credentials.
