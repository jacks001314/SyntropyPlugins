import { useMemo } from 'react'

import { TeX } from './math.jsx'
import { useApp } from './hooks.js'
import { usePageText } from './page-links.jsx'

function safeHref(raw) {
  const href = String(raw ?? '').trim()
  if (/^(https?:|mailto:)/iu.test(href)) return href
  return ''
}

function inlineNodes(text, keyPrefix = 'i') {
  const source = String(text ?? '')
  const nodes = []
  const pattern = /(\$\$[\s\S]+?\$\$|\$[^$\n]+?\$|`[^`\n]+`|\*\*[^*\n]+\*\*|==[^=\n]+==|\*[^*\n]+\*|\[[^\]\n]+\]\([^)\n]+\))/u
  let rest = source
  let index = 0
  while (rest) {
    const match = pattern.exec(rest)
    if (!match) {
      nodes.push(rest)
      break
    }
    if (match.index > 0) nodes.push(rest.slice(0, match.index))
    const token = match[0]
    const key = `${keyPrefix}-${index++}`
    if (token.startsWith('$$')) {
      nodes.push(<TeX key={key} tex={token.slice(2, -2)} display />)
    } else if (token.startsWith('$')) {
      nodes.push(<TeX key={key} tex={token.slice(1, -1)} />)
    } else if (token.startsWith('`')) {
      nodes.push(<code key={key}>{token.slice(1, -1)}</code>)
    } else if (token.startsWith('**')) {
      nodes.push(<strong key={key}>{inlineNodes(token.slice(2, -2), key)}</strong>)
    } else if (token.startsWith('==')) {
      nodes.push(<mark key={key}>{inlineNodes(token.slice(2, -2), key)}</mark>)
    } else if (token.startsWith('*')) {
      nodes.push(<em key={key}>{inlineNodes(token.slice(1, -1), key)}</em>)
    } else {
      const link = /^\[([^\]]+)\]\(([^)]+)\)$/u.exec(token)
      const href = safeHref(link?.[2])
      if (href) {
        nodes.push(<a key={key} href={href} target="_blank" rel="noreferrer noopener">{link[1]}</a>)
      } else {
        nodes.push(link?.[1] ?? token)
      }
    }
    rest = rest.slice(match.index + token.length)
  }
  return nodes
}

function Inline({ text }) {
  const nodes = useMemo(() => inlineNodes(text), [text])
  return <>{nodes}</>
}

function splitTableRow(line) {
  return line.trim().replace(/^\||\|$/gu, '').split('|').map(cell => cell.trim())
}

function isTableSeparator(line) {
  return /^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?\s*$/u.test(line)
}

function renderBlocks(source) {
  const lines = String(source ?? '').replace(/\r\n?/gu, '\n').split('\n')
  const blocks = []
  let index = 0
  let blockKey = 0

  const push = node => {
    blocks.push(<div key={`b-${blockKey++}`} className="aha-markdown-block">{node}</div>)
  }

  while (index < lines.length) {
    const line = lines[index]
    if (!line.trim()) {
      index += 1
      continue
    }

    const fence = /^\s*(```|~~~)\s*([\w-]*)\s*$/u.exec(line)
    if (fence) {
      const marker = fence[1]
      const language = fence[2]
      index += 1
      const code = []
      while (index < lines.length && !lines[index].trim().startsWith(marker)) {
        code.push(lines[index])
        index += 1
      }
      if (index < lines.length) index += 1
      push(<pre className="aha-codeBlock" data-lang={language || undefined}><code>{code.join('\n')}</code></pre>)
      continue
    }

    if (/^\s*(\$\$|\\\[)/u.test(line)) {
      const displayMarker = line.trim().startsWith('$$') ? '$$' : '\\]'
      const openMarker = displayMarker === '$$' ? '$$' : '\\['
      let tex = line.trim().slice(openMarker.length)
      index += 1
      const inlineClosed = tex.endsWith(displayMarker) && (displayMarker === '$$' ? tex.length > 2 : tex.length > 2)
      if (inlineClosed) {
        tex = tex.slice(0, -displayMarker.length)
      } else {
        const collected = [tex]
        while (index < lines.length) {
          const current = lines[index]
          index += 1
          if (current.trim().endsWith(displayMarker)) {
            collected.push(current.trim().slice(0, -displayMarker.length))
            break
          }
          collected.push(current)
        }
        tex = collected.join('\n')
      }
      push(<TeX tex={tex.trim()} display />)
      continue
    }

    const heading = /^\s{0,3}(#{1,6})\s+(.+?)\s*#*\s*$/u.exec(line)
    if (heading) {
      const level = heading[1].length
      const Tag = `h${Math.min(level, 6)}`
      push(<Tag><Inline text={heading[2]} /></Tag>)
      index += 1
      continue
    }

    if (/^\s{0,3}((\*\s*){3,}|(-\s*){3,}|(_\s*){3,})$/u.test(line)) {
      push(<hr />)
      index += 1
      continue
    }

    if (/^\s{0,3}>/u.test(line)) {
      const quoted = []
      while (index < lines.length && /^\s{0,3}>/u.test(lines[index])) {
        quoted.push(lines[index].replace(/^\s{0,3}>\s?/u, ''))
        index += 1
      }
      push(<blockquote><Inline text={quoted.join('\n')} /></blockquote>)
      continue
    }

    if (index + 1 < lines.length && lines[index].includes('|') && isTableSeparator(lines[index + 1])) {
      const head = splitTableRow(lines[index])
      index += 2
      const rows = []
      while (index < lines.length && lines[index].includes('|') && lines[index].trim()) {
        rows.push(splitTableRow(lines[index]))
        index += 1
      }
      push(<table><thead><tr>{head.map((cell, cellIndex) => <th key={cellIndex}><Inline text={cell} /></th>)}</tr></thead><tbody>{rows.map((row, rowIndex) => <tr key={rowIndex}>{row.map((cell, cellIndex) => <td key={cellIndex}><Inline text={cell} /></td>)}</tr>)}</tbody></table>)
      continue
    }

    const bullet = /^\s{0,3}([-*+])\s+(.+)$/u.exec(line)
    const numbered = /^\s{0,3}(\d+)[.)]\s+(.+)$/u.exec(line)
    if (bullet || numbered) {
      const ordered = Boolean(numbered)
      const pattern = ordered ? /^\s{0,3}\d+[.)]\s+(.+)$/u : /^\s{0,3}[-*+]\s+(.+)$/u
      const entries = []
      while (index < lines.length) {
        const match = pattern.exec(lines[index])
        if (!match) break
        entries.push(<li key={entries.length}><Inline text={match[1]} /></li>)
        index += 1
      }
      push(ordered ? <ol>{entries}</ol> : <ul>{entries}</ul>)
      continue
    }

    const paragraph = [line.trim()]
    index += 1
    while (index < lines.length) {
      const current = lines[index]
      if (!current.trim()) break
      if (/^\s{0,3}(#{1,6}\s+|>|([-*+]|\d+[.)])\s+|```|~~~)/u.test(current)) break
      if (current.includes('|') && index + 1 < lines.length && isTableSeparator(lines[index + 1])) break
      paragraph.push(current.trim())
      index += 1
    }
    push(<p><Inline text={paragraph.join('\n')} /></p>)
  }

  return blocks
}

// Local Markdown renderer used by the standalone plugin app. It intentionally
// ignores raw HTML: output is always constructed with React elements, while
// math is rendered through KaTeX with trust disabled.
export function RichText({ text, compact = false, streaming = false, className = '' }) {
  const { t } = useApp()
  const pages = usePageText(text)
  const blocks = useMemo(() => renderBlocks(text), [text])
  const classes = ['aha-markdown', className].filter(Boolean).join(' ')
  return <div className={classes} data-compact={compact ? 'true' : undefined} data-streaming={streaming ? 'true' : undefined} aria-label={streaming ? t('loading') : undefined} {...pages}>{blocks}</div>
}
