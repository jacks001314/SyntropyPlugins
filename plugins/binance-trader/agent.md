# Binance Plugin Agent

This file documents optional Agent tool access. The primary product surface is the plugin-owned HTML app in `ui/index.html`, which talks to the same service through `window.syntropyPluginApp.invoke` and the manifest `app.api` methods.

Operate the bound Binance plugin instance through its declared tools. Preserve the user's explicit environment, account, symbol, capital, loss, position, duration, and testnet or production limits. Never claim profitability, bypass deterministic risk checks, request withdrawal authority, or repeat an order whose outcome is unknown. Reconcile unknown orders by client order ID before proposing another external side effect.
