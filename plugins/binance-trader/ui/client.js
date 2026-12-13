export function mount({ root, call, signal }) {
  const style = document.createElement("style");
  style.textContent = `
    :host {
      display: block;
      min-height: 100%;
      color-scheme: dark;
    }
    * { box-sizing: border-box; }
    .plugin-root {
      min-height: 100%;
      padding: 24px;
      background: #0d0f12;
      color: #f4f6f8;
      font: 14px/1.5 system-ui, sans-serif;
    }
    .shell { max-width: 1100px; margin: 0 auto; }
    .grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      gap: 12px;
      margin: 20px 0;
    }
    .card {
      border: 1px solid #29313a;
      border-radius: 12px;
      padding: 16px;
      background: #15191e;
    }
    .safe { color: #55dda0; }
    .warn { color: #ffcb6b; }
    .muted { color: #9ba5b3; }
    h1 { margin: 0; font-size: 24px; }
    h2 { font-size: 15px; margin: 0 0 14px; }
    .metric { display: block; font-size: 22px; margin-top: 8px; }
    .stack { display: grid; gap: 10px; align-content: start; grid-auto-rows: max-content; }
    label { display: grid; gap: 5px; color: #c3cad3; }
    input, select, button {
      font: inherit;
      border-radius: 7px;
      border: 1px solid #35404c;
      background: #0f1317;
      color: #fff;
      padding: 9px;
    }
    button {
      background: #1d6ee8;
      border-color: #1d6ee8;
      cursor: pointer;
    }
    button.danger { background: #a92b3a; border-color: #a92b3a; }
    button:disabled { cursor: not-allowed; opacity: .5; }
    button:focus-visible, input:focus-visible, select:focus-visible {
      outline: 2px solid #8ab4ff;
      outline-offset: 2px;
    }
    .actions { display: flex; gap: 8px; flex-wrap: wrap; }
    .output {
      white-space: pre-wrap;
      overflow: auto;
      min-height: 56px;
      margin: 0;
      color: #cfe1f5;
    }
  `;

  const panel = document.createElement("div");
  panel.className = "plugin-root";
  panel.innerHTML = `
    <main class="shell">
      <h1>Binance Trader</h1>
      <p class="muted">Isolated Testnet workbench. Every action goes through the Syntropy capability bridge.</p>
      <div class="grid">
        <section class="card"><span>Environment</span><strong id="environment" class="metric">Loading...</strong></section>
        <section class="card"><span>Trading</span><strong id="trading" class="metric warn">Unknown</strong></section>
        <section class="card"><span>Database schema</span><strong id="schema" class="metric">-</strong></section>
      </div>
      <div class="grid">
        <section class="card stack">
          <h2>Market price</h2>
          <label>Symbol<input id="ticker-symbol" value="BTCUSDT" maxlength="20"></label>
          <button data-method="binance.ticker_price" data-form="ticker">Read price</button>
        </section>
        <section class="card stack">
          <h2>Deterministic backtest</h2>
          <label>Symbol<input id="backtest-symbol" value="BTCUSDT"></label>
          <label>Prices<input id="prices" value="100,105,110"></label>
          <button data-method="binance.backtest_start" data-form="backtest">Start job</button>
        </section>
        <section class="card stack">
          <h2>Testnet MARKET order</h2>
          <label>Idempotency key<input id="order-key" placeholder="strategy-run-001"></label>
          <label>Symbol<input id="order-symbol" value="BTCUSDT"></label>
          <label>Side<select id="side"><option>BUY</option><option>SELL</option></select></label>
          <label>Notional USD<input id="notional" type="number" min="0.01" step="0.01" value="10"></label>
          <button data-method="binance.submit_order" data-form="order">Submit under grant</button>
        </section>
        <section class="card stack">
          <h2>Safety controls</h2>
          <label>Kill reason<input id="kill-reason" value="operator"></label>
          <div class="actions">
            <button class="danger" data-method="binance.kill_switch" data-form="kill">Kill trading</button>
            <button data-method="binance.kill_switch_reset" data-form="reset">Confirmed reset</button>
          </div>
        </section>
      </div>
      <section class="card stack">
        <h2>Result</h2>
        <pre id="output" class="output">Waiting for host...</pre>
      </section>
    </main>
  `;
  root.append(style, panel);

  const $ = (selector) => root.querySelector(selector);

  function show(value) {
    const output = $("#output");
    if (output) output.textContent = JSON.stringify(value, null, 2);
  }

  function params(form) {
    if (form === "ticker") return { symbol: $("#ticker-symbol").value };
    if (form === "backtest") {
      return {
        symbol: $("#backtest-symbol").value,
        prices: $("#prices").value.split(",").map(Number),
      };
    }
    if (form === "order") {
      return {
        idempotencyKey: $("#order-key").value,
        symbol: $("#order-symbol").value,
        side: $("#side").value,
        notionalUsd: Number($("#notional").value),
      };
    }
    if (form === "kill") return { reason: $("#kill-reason").value };
    if (form === "reset") return { operatorConfirmed: true };
    return {};
  }

  async function loadStatus() {
    try {
      const value = await call("binance.status");
      if (signal.aborted) return;
      $("#environment").textContent = value.environment || "Unavailable";
      const trading = $("#trading");
      trading.textContent = value.tradingEnabled ? "Enabled" : "Disabled";
      trading.className = `metric ${value.tradingEnabled ? "safe" : "warn"}`;
      $("#schema").textContent = String(value.databaseSchema ?? "-");
      show(value);
    } catch (error) {
      if (!signal.aborted) show({ error: error instanceof Error ? error.message : String(error) });
    }
  }

  for (const button of root.querySelectorAll("button[data-method]")) {
    button.addEventListener("click", async () => {
      button.disabled = true;
      try {
        const value = await call(button.dataset.method, params(button.dataset.form));
        if (!signal.aborted) show(value);
      } catch (error) {
        if (!signal.aborted) {
          show({ error: error instanceof Error ? error.message : String(error) });
        }
      } finally {
        if (button.isConnected) button.disabled = false;
      }
    });
  }

  void loadStatus();

  return () => {
    root.replaceChildren();
  };
}

