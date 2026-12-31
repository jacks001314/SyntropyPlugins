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
        return {
          ok: false,
          error: { code: 'connection', message: error?.message || '插件应用调用失败。' },
        }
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
