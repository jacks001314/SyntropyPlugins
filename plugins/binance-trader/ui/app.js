const root = document.getElementById('app-root') || document.body
const abort = new AbortController()
const signal = abort.signal
window.addEventListener('pagehide', () => abort.abort(), { once: true })

const $ = (selector) => root.querySelector(selector)
const $$ = (selector) => root.querySelectorAll(selector)

function hostBridge() {
  const bridge = globalThis.syntropyPluginApp
  if (!bridge || typeof bridge.invoke !== 'function') {
    throw new Error('当前环境不支持插件应用桥接，请在 Syntropy 桌面端打开。')
  }
  return bridge
}

async function call(method, params = {}) {
  if (signal.aborted) throw new DOMException('插件界面已关闭', 'AbortError')
  return await hostBridge().invoke(method, params, { signal })
}

function show(value) {
  const output = $('#output')
  if (output) output.textContent = JSON.stringify(value, null, 2)
}

function readForm(form) {
  if (form === 'ticker') return { symbol: $('#ticker-symbol').value.trim() }
  if (form === 'backtest') {
    return {
      symbol: $('#backtest-symbol').value.trim(),
      prices: $('#prices').value.split(',').map((item) => Number(item.trim())).filter((item) => Number.isFinite(item) && item > 0),
    }
  }
  if (form === 'order') {
    return {
      idempotencyKey: $('#order-key').value.trim(),
      symbol: $('#order-symbol').value.trim(),
      side: $('#side').value,
      notionalUsd: Number($('#notional').value),
    }
  }
  if (form === 'reconcile') return { idempotencyKey: $('#reconcile-idempotency').value.trim() }
  if (form === 'kill') return { reason: $('#kill-reason').value.trim() || 'operator' }
  if (form === 'reset') return { operatorConfirmed: true }
  return {}
}

function renderStatus(value) {
  $('#environment').textContent = value.environment || 'Unavailable'
  const trading = $('#trading')
  trading.textContent = value.tradingEnabled ? 'Enabled' : 'Disabled'
  trading.className = `metric ${value.tradingEnabled ? 'safe' : 'warn'}`
  $('#schema').textContent = String(value.databaseSchema ?? '-')
  const kill = $('#kill-state')
  kill.textContent = value.tradingEnabled ? 'Clear' : 'Blocked'
  kill.className = `metric ${value.tradingEnabled ? 'safe' : 'warn'}`
}

async function loadStatus() {
  try {
    const value = await call('binance.status')
    if (signal.aborted) return
    renderStatus(value)
    show(value)
  } catch (error) {
    if (!signal.aborted) show({ error: error instanceof Error ? error.message : String(error) })
  }
}

async function runAction(button) {
  if (button.disabled) return
  const method = button.dataset.method
  if (!method) return
  button.disabled = true
  try {
    const value = await call(method, readForm(button.dataset.form))
    if (signal.aborted) return
    show(value)
    if (value && (value.environment !== undefined || value.tradingEnabled !== undefined)) renderStatus(value)
  } catch (error) {
    if (!signal.aborted) show({ error: error instanceof Error ? error.message : String(error) })
  } finally {
    if (button.isConnected) button.disabled = false
  }
}

for (const button of $$('button[data-method]')) {
  button.addEventListener('click', () => void runAction(button))
}
$('#refresh')?.addEventListener('click', (event) => {
  const button = event.currentTarget
  button.disabled = true
  void loadStatus().finally(() => { if (button.isConnected) button.disabled = false })
})
$('#clear-output')?.addEventListener('click', () => { show({}) })

void loadStatus()
