import React from 'react'
import { createRoot } from 'react-dom/client'
import 'katex/dist/katex.min.css'

import { App } from './ui/App.jsx'
import { STYLE } from './ui/styles.js'
import { en, format, zh } from './ui/i18n.js'

function applyBaseStyles() {
  let style = document.getElementById('aha-tutor-base-style')
  if (!style) {
    style = document.createElement('style')
    style.id = 'aha-tutor-base-style'
    style.textContent = `${STYLE}
html,body,#root{margin:0;width:100%;height:100%;}
body{overflow:hidden;background:#fafafa;color:#1f2328;}
#root{display:flex;min-height:0;}
`
    document.head.appendChild(style)
  }
  try {
    const saved = window.localStorage.getItem('aha-tutor:locale')
    if (saved === 'en' || saved === 'zh') return saved
  } catch {
    // localStorage may be unavailable in the sandbox.
  }
  return String(navigator.language || '').toLowerCase().startsWith('zh') ? 'zh' : 'en'
}

function makeTranslator(language) {
  const dictionary = language === 'zh' ? zh : en
  return (key, values) => format(dictionary[key] ?? zh[key] ?? key, values)
}

// A rejected bridge.invoke is a transport error, but the reason matters:
// the platform rejects requests over its 1 MiB limit with payload_too_large,
// a long call times out, and a session that was replaced says so. Mapping
// every rejection to `connection` told the learner to restart DSH when the
// real cause was the request size. Known transport failures get their own
// code; everything else stays `connection`.
function bridgeError(error) {
  const message = String(error?.message ?? error ?? '').trim()
  const lower = message.toLowerCase()
  if (error?.name === 'AbortError' || lower.includes('取消') || lower.includes('aborted') || lower.includes('canceled')) {
    return { code: 'cancelled', message: message || '插件应用调用已取消' }
  }
  if (lower.includes('payload_too_large') || lower.includes('payload too large') || lower.includes('参数过大') || lower.includes('exceed')) {
    return { code: 'payload-too-large', message: message || '请求内容超过了平台允许的大小上限。' }
  }
  if (lower.includes('timeout') || lower.includes('超时')) {
    return { code: 'timeout', message: message || '插件应用调用超时，请重试。' }
  }
  if (lower.includes('失效') || lower.includes('已更新') || lower.includes('stale')) {
    return { code: 'stale-session', message: message || '插件应用已更新或失效，请重新打开。' }
  }
  return { code: 'connection', message: message || '插件应用调用失败。' }
}

function makeRpc() {
  const channel = {
    async call(_scope, endpoint, payload) {
      const bridge = window.syntropyPluginApp
      if (typeof bridge?.invoke !== 'function') {
        return {
          ok: false,
          error: { code: 'bridge-unavailable', message: 'Syntropy 插件应用桥不可用，请从插件工作台打开此页面。' },
        }
      }
      try {
        const response = await bridge.invoke('teacher.dsh', {
          endpoint,
          payload: payload ?? {},
        })
        if (!response || typeof response !== 'object') {
          return { ok: false, error: { code: 'empty-response', message: '插件返回了空响应。' } }
        }
        return response
      } catch (error) {
        return { ok: false, error: bridgeError(error) }
      }
    },
  }
  return channel
}

const dsh = Object.freeze({
  selectPanel() {},
  async openWorkspace() {
    return false
  },
  openBoardTab() {
    return false
  },
})

function Bootstrap() {
  const language = applyBaseStyles()
  const t = makeTranslator(language)
  const rpc = React.useMemo(makeRpc, [])
  return React.createElement(App, { rpc, t, language, dsh })
}

const container = document.getElementById('root')
createRoot(container).render(React.createElement(Bootstrap))
