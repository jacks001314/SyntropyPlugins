// Layout-faithful transcription of a PDF page for the exam authoring agent.
//
// The node runtime of the plugin agent has no PDF viewer and no image tool, so
// it can only read text returned by the plugin tools. A plain text extractor
// loses the structure of school exam papers: formulas are typeset from raised
// or lowered runs (superscripts/subscripts), glyph runs from symbol fonts and
// several math fonts per line, and figures are embedded images. This module
// turns the per-glyph runs pdf.js reports (text, position, size) back into
// readable lines:
//   * runs are clustered into visual lines by vertical extent (math fonts sit
//     a little higher than the CJK baseline);
//   * raised/smaller digits become x^{2}, lowered ones become S_{1};
//   * scripts inside a multi-character math chunk are attached to the glyph
//     they follow, so "x y" + raised 3 becomes x^{3}y;
//   * a raised and a lowered run stacked after an operator become \frac{1}{2};
//   * symbol-font private-use code points are mapped back to math characters;
//   * original page figures are referenced as [原卷图 assets/fig-pN-M.jpg].
//
// The exam page (browser, pdf.js) writes the result as <pdf>.layout.md and
// crops the original figures into assets/. The raw PDF stays in the work dir.

// Symbol-font private-use code points -> Unicode.
export const PDF_SYMBOL_MAP = {
  0xf03c: '<',
  0xf03e: '>',
  0xf044: '\u0394', // Delta / triangle in Symbol font
  0xf05c: '\u2234', // therefore
  0xf0a2: '\u2032', // prime
  0xf0a3: '\u2264', // <=
  0xf0a5: '\u221e',
  0xf0a6: '\u2191',
  0xf0a7: '\u2193',
  0xf0ab: '\u2194',
  0xf0ac: '\u2190',
  0xf0ae: '\u2192',
  0xf0b0: '\u00b0', // degree
  0xf0b1: '\u00b1', // plus-minus
  0xf0b2: '\u2033',
  0xf0b3: '\u2265',
  0xf0b4: '\u00d7', // times
  0xf0b5: '\u221d',
  0xf0b6: '\u2202',
  0xf0b7: '\u2022',
  0xf0b8: '\u00f7', // divide
  0xf0b9: '\u2260', // not equal
  0xf0ba: '\u2261',
  0xf0bb: '\u2248',
  0xf0bc: '\u2026',
  0xf0bd: '|',
  0xf0be: '\u2015',
  0xf0c4: '\u2297',
  0xf0c5: '\u2295',
  0xf0c6: '\u2205',
  0xf0c7: '\u2229',
  0xf0c8: '\u222a',
  0xf0cc: '\u2282',
  0xf0cd: '\u2286',
  0xf0ce: '\u2208',
  0xf0cf: '\u2209',
  0xf0d0: '\u2220', // angle
  0xf0d1: '\u2207',
  0xf0d5: '\u220f',
  0xf0d6: '\u221a', // sqrt
  0xf0d7: '\u22c5', // dot operator
  0xf0d8: '\u00ac',
  0xf0d9: '\u2227',
  0xf0da: '\u2228',
  0xf0db: '\u21d4',
  0xf0de: '\u21d2',
  0xf0e5: '\u2211',
}
// Multi-piece glyphs that Word uses to build tall braces / brackets. They
// carry no readable content of their own; keeping them would only add noise.
const SYMBOL_PIECES = new Set([0xf0e6, 0xf0e7, 0xf0e8, 0xf0f6, 0xf0f7, 0xf0f8, 0xf0ec, 0xf0ed, 0xf0ee, 0xf0ef])
// F0F2 is the tall brace piece too (page 8 / 14 answer explanations).

export const UNKNOWN_GLYPH = '\u25a1' // the model is told this means "unreadable glyph"

export function mapPdfSymbols(text) {
  let out = ''
  for (const ch of String(text ?? '')) {
    const cp = ch.codePointAt(0)
    if (cp >= 0xe000 && cp <= 0xf8ff) {
      if (SYMBOL_PIECES.has(cp)) continue
      const mapped = PDF_SYMBOL_MAP[cp]
      out += mapped !== undefined ? mapped : UNKNOWN_GLYPH
      continue
    }
    out += ch
  }
  return out
}

function isCjk(ch) {
  if (!ch) return false
  const cp = ch.codePointAt(0)
  return (cp >= 0x4e00 && cp <= 0x9fff) || (cp >= 0x3400 && cp <= 0x4dbf) || (cp >= 0x3000 && cp <= 0x303f) || (cp >= 0xff00 && cp <= 0xffef) || cp === 0x2018 || cp === 0x2019 || cp === 0x201c || cp === 0x201d || cp === 0x2026 || cp === 0x2014
}
function hasCjk(text) {
  for (const ch of String(text ?? '')) if (isCjk(ch)) return true
  return false
}
// Text that may sit in a script (exponent, index, numerator/denominator).
function isScriptText(text) {
  const first = [...String(text ?? '').trim()][0] ?? ''
  if (!first || isCjk(first)) return false
  return /[0-9A-Za-z+\-−=<>()\[\]|]/.test(first) || first.codePointAt(0) >= 0x0391 || 'Δ△∠⊥∥≌≤≥≠°′±×÷⋅·'.includes(first)
}
function isOperatorBase(text) {
  const t = String(text ?? '').trim()
  return t.length > 0 && /^[=+\-−×÷·,;:(/\[\]<>]+$/.test(t)
}

// One page. items: [{ str, transform: [a,b,c,d,e,f], width, height }] exactly
// as pdf.js getTextContent({disableNormalization:true}) returns them.
// options.figures: [{ name, x, y, w, h }] original raster figures on this page
// in PDF user-space points (y up). Returns { text, lines }.
export function transcribePdfPage(items, options = {}) {
  const page = options.page ?? 0
  const figures = [...(options.figures ?? [])].map(f => ({ ...f })).sort((a, b) => (b.y + b.h) - (a.y + a.h) || a.x - b.x)
  const runs = []
  for (const it of items ?? []) {
    if (!it || typeof it.str !== 'string' || !it.str) continue
    const s = mapPdfSymbols(it.str)
    if (!s.trim()) continue
    if (/^[．﹒·。]+$/u.test(s.trim())) continue
    const t = it.transform || [1, 0, 0, 1, 0, 0]
    const h = Number(it.height) || 0
    runs.push({ s, x: +t[4], y: +t[5], w: Number(it.width) || 0, h })
  }
  // Some pdf.js versions report height 0 for text; fall back to a body guess.
  if (!runs.length) {
    const onlyFigs = figures.map(f => ({ y: f.y + f.h, text: figureMarker(f, page) }))
    return { text: onlyFigs.map(l => l.text).join('\n'), lines: onlyFigs }
  }
  // Body size = most frequent run height (school papers mix a few fonts).
  const freq = new Map()
  for (const it of runs) { if (it.h <= 0) continue; const k = Math.round(it.h * 2) / 2; freq.set(k, (freq.get(k) || 0) + 1) }
  let body = 0, best = -1
  for (const [k, n] of freq) if (n > best) { best = n; body = k }
  if (body <= 0) body = 10
  // Watermark / banner lines repeated near the top of every page (training
  // school ad, QR prompt) are layout chrome, not exam content. The document
  // title of page 1 is set in display sizes (>= 1.45 body); everything that
  // sits above the highest normal-size line on a page belongs to the banner.
  const normal = runs.filter(it => it.h > 0 && it.h <= body * 1.45)
  const topNormal = Math.max(...normal.map(it => it.y), -Infinity)
  if (Number.isFinite(topNormal)) {
    const kept = runs.filter(it => !(it.y > topNormal + body * 0.9))
    if (kept.length) runs.splice(0, runs.length, ...kept)
  }
  for (const it of runs) it.small = it.h > 0 && it.h < body * 0.84
  const isSmall = it => it.small

  const mains = runs.filter(it => !isSmall(it))
  const smalls = runs.filter(isSmall)

  // Cluster ordinary runs into visual lines. A line owns a vertical extent
  // [bottom, top]; runs join the line they overlap most. This keeps Cambria
  // Math variables (baseline 2-3pt higher than the CJK baseline) on the same
  // line, while separate printed lines (18-20pt apart) stay separate.
  mains.sort((a, b) => b.y - a.y || a.x - b.x)
  const lines = []
  for (const it of mains) {
    const bottom = it.y, top = it.y + Math.max(it.h, body * 0.8)
    let chosen = null, bestOverlap = 0
    for (const line of lines) {
      const overlap = Math.min(top, line.top) - Math.max(bottom, line.bottom)
      const minH = Math.min(top - bottom, line.top - line.bottom)
      if (overlap > bestOverlap && overlap >= minH * 0.42) { chosen = line; bestOverlap = overlap }
    }
    if (chosen) {
      chosen.items.push(it)
      chosen.bottom = Math.min(chosen.bottom, bottom)
      chosen.top = Math.max(chosen.top, top)
    } else {
      lines.push({ y: it.y, bottom, top, items: [it] })
    }
  }
  // A small run belongs to the line whose vertical extent is nearest to it
  // (scripts sit slightly below the baseline or above the cap height).
  for (const it of smalls) {
    const sBottom = it.y, sTop = it.y + Math.max(it.h, body * 0.4)
    let chosen = null, bestDistance = Infinity
    for (const line of lines) {
      let distance = 0
      if (sBottom > line.top) distance = sBottom - line.top
      else if (sTop < line.bottom) distance = line.bottom - sTop
      // Prefer a line that horizontally spans the script's position.
      const xs = line.items.map(m => m.x), xe = line.items.map(m => m.x + m.w)
      const outside = it.x < Math.min(...xs) - body * 1.5 || it.x > Math.max(...xe) + body * 1.5
      if (outside) distance += body * 0.5
      if (distance < bestDistance) { bestDistance = distance; chosen = line }
    }
    if (chosen && bestDistance <= body * 1.6) {
      chosen.items.push(it)
      chosen.bottom = Math.min(chosen.bottom, sBottom)
      chosen.top = Math.max(chosen.top, sTop)
    } else {
      // A line made only of small runs (display fractions in answer pages).
      lines.push({ y: it.y, bottom: sBottom, top: sTop, items: [it], smallOnly: true })
    }
  }

  for (const line of lines) line.items.sort((a, b) => a.x - b.x || b.y - a.y)

  // A small triangle/letter run that sits right after a base letter on the same
  // baseline and is followed by more small capitals (SΔABC, SABD) belongs to the
  // same symbol: merge consecutive small runs that touch horizontally.
  for (const line of lines) {
    if (line.smallOnly) continue
    const merged = []
    for (const it of line.items) {
      const prev = merged[merged.length - 1]
      if (prev && isSmall(it) && isSmall(prev) && Math.abs(it.y - prev.y) <= 0.35 && !hasCjk(it.s) && !hasCjk(prev.s) && it.x - (prev.x + prev.w) < body * 0.12 && it.x >= prev.x) {
        // do not merge script runs that will be attached to bases; only merge
        // when there is no base run between them.
        const between = line.items.some(m => !isSmall(m) && m.x >= prev.x && m.x < it.x)
        if (!between) { prev.s += it.s; prev.w = it.x + it.w - prev.x; continue }
      }
      merged.push({ ...it })
    }
    line.items = merged
  }

  // Assign scripts to the base glyph run they follow.
  for (const line of lines) {
    if (line.smallOnly) {
      for (const it of line.items) it.role = 'normal'
      continue
    }
    const bases = line.items.filter(m => !isSmall(m))
    for (const it of line.items) {
      it.role = 'normal'
      if (!isSmall(it) || !isScriptText(it.s)) continue
      let inside = null, after = null, afterGap = Infinity
      for (const m of bases) {
        const mStart = m.x, mEnd = m.x + m.w
        const cjkBase = hasCjk(m.s)
        if (!cjkBase && m.s.trim().length > 1 && it.x > mStart + 0.35 && it.x < mEnd - 0.35) {
          if (!inside || mStart > inside.x) inside = m
          continue
        }
        const gap = it.x - mEnd
        const tolerance = Math.max(1.8, body * (isOperatorBase(m.s) ? 0.32 : 0.22))
        if (gap >= -0.45 && gap <= tolerance && gap < afterGap) { after = m; afterGap = gap }
      }
      const base = inside || after
      if (!base) continue
      const dy = it.y - base.y
      const raised = dy >= Math.max(0.9, body * 0.11) && dy <= body * 1.35
      const dropped = dy <= -Math.max(0.28, body * 0.025) && dy >= -body * 1.1
      if (!raised && !dropped) continue
      it.role = raised ? 'sup' : 'sub'
      it.base = base
    }
  }

  const out = []
  for (const line of lines) {
    const text = renderLine(line)
    if (!text) continue
    // Lines made only of emphasis dots or the printed page footer.
    if (/^[．.·。\s]+$/u.test(text)) continue
    if (/^第\s*\d+\s*页\s*[/／]?\s*共\s*\d+\s*页$/u.test(text)) continue
    out.push({ y: +line.y.toFixed(1), text })
  }

  // Insert original-figure references where the figure sits on the page.
  for (const fig of figures) {
    const marker = { y: +(fig.y + fig.h).toFixed(1), text: figureMarker(fig, page), figure: true }
    // first line below the top of the figure
    const index = out.findIndex(l => l.y < marker.y - 0.5)
    if (index < 0) out.push(marker)
    else out.splice(index, 0, marker)
  }

  return { text: out.map(l => l.text).join('\n'), lines: out }
}

function figureMarker(fig, page) {
  const name = fig.name || `fig-p${page}-1.jpg`
  return `[原卷图 assets/${name}]`
}

function renderLine(line) {
  const items = line.items
  if (line.smallOnly) return joinNormal(items.filter(it => it.str || it.s))

  // Split multi-character math chunks around scripts that sit inside them.
  const splitBases = new Map()
  for (const m of items) {
    if (m.small || (m.role && m.role !== 'normal')) continue
    if (hasCjk(m.s) || m.s.trim().length <= 1) continue
    const inner = items.filter(it => (it.role === 'sup' || it.role === 'sub') && it.base === m && it.x > m.x + 0.35 && it.x < m.x + m.w - 0.35)
    if (!inner.length) continue
    const chars = [...m.s]
    const boundaries = new Map()
    for (const script of inner) {
      const fraction = m.w > 0 ? (script.x - m.x) / m.w * chars.length : 1
      const k = Math.max(1, Math.min(chars.length - 1, Math.round(fraction)))
      if (!boundaries.has(k)) boundaries.set(k, [])
      boundaries.get(k).push(script)
      script.boundary = k
    }
    const cuts = [...boundaries.keys()].sort((a, b) => a - b)
    const segs = []
    let start = 0
    for (const cut of cuts) {
      const text = chars.slice(start, cut).join('').trim()
      segs.push({ text, x: m.x + m.w * start / chars.length, w: m.w * (cut - start) / chars.length, end: cut })
      start = cut
    }
    const tail = chars.slice(start).join('').trim()
    segs.push({ text: tail, x: m.x + m.w * start / chars.length, w: m.w * (chars.length - start) / chars.length, end: chars.length })
    splitBases.set(m, segs)
  }

  // Groups in reading order (x).
  const groups = []
  for (const it of items) {
    if (it.role === 'sup' || it.role === 'sub') continue
    if (it.small) { groups.push({ kind: 'plain', x: it.x, w: it.w, s: it.s, small: true }); continue }
    const base = it
    const scripts = items.filter(s => (s.role === 'sup' || s.role === 'sub') && s.base === base)
    if (splitBases.has(base)) {
      const segs = splitBases.get(base)
      for (const seg of segs) {
        const atCut = scripts.filter(s => s.boundary === seg.end).sort((a, b) => a.x - b.x || b.y - a.y)
        if (seg.text) groups.push({ kind: 'normal', x: seg.x, w: seg.w, s: seg.text })
        if (atCut.length) groups.push({ kind: 'scripts', x: base.x + base.w * seg.end / [...base.s].length, w: 0, scripts: atCut, baseText: seg.text, boundary: seg.end })
      }
      // scripts attached after the whole chunk (not split inside)
      const tailScripts = scripts.filter(s => s.boundary === undefined).sort((a, b) => a.x - b.x || b.y - a.y)
      if (tailScripts.length) groups.push({ kind: 'scripts', x: Math.max(base.x + base.w, tailScripts[0].x), scripts: tailScripts, baseText: base.s })
      continue
    }
    groups.push({ kind: 'normal', x: base.x, w: base.w, s: base.s })
    if (scripts.length) groups.push({ kind: 'scripts', x: scripts[0].x, scripts: scripts.sort((a, b) => a.x - b.x || b.y - a.y), baseText: base.s })
  }
  groups.sort((a, b) => a.x - b.x || b.y - a.y)
  // Merge consecutive normal groups of the same original? Not needed.

  let text = ''
  let prevEnd = null
  for (const g of groups) {
    if (g.kind === 'scripts') {
      text += formatScripts(g.scripts, g.baseText)
      const maxEnd = Math.max(...g.scripts.map(s => s.x + s.w))
      prevEnd = prevEnd === null ? maxEnd : Math.max(prevEnd, maxEnd)
      continue
    }
    const s = g.s
    if (!s) continue
    if (prevEnd !== null) {
      const gap = g.x - prevEnd
      if (gap >= 10) text += '   '
      else if (gap >= 1.3 && !(isCjk(text.slice(-1)) && isCjk(s[0]))) text += ' '
    }
    text += s
    prevEnd = prevEnd === null ? g.x + g.w : Math.max(prevEnd, g.x + g.w)
  }
  return text.replace(/\s+/gu, m => (m.length >= 3 ? '   ' : m)).trim()
}

function joinNormal(items) {
  let text = '', prevEnd = null
  for (const it of items) {
    const s = it.s
    if (prevEnd !== null) {
      const gap = it.x - prevEnd
      if (gap >= 10) text += '   '
      else if (gap >= 1.3 && !(isCjk(text.slice(-1)) && isCjk(s[0]))) text += ' '
    }
    text += s
    prevEnd = prevEnd === null ? it.x + it.w : Math.max(prevEnd, it.x + it.w)
  }
  return text.trim()
}

// Format the script runs attached to one base atom / boundary.
function formatScripts(scripts, baseText) {
  const sups = scripts.filter(s => s.role === 'sup')
  const subs = scripts.filter(s => s.role === 'sub')
  if (sups.length && subs.length && isOperatorBase(baseText)) {
    return `\\frac{${joinRole(sups)}}{${joinRole(subs)}}`
  }
  let out = ''
  if (sups.length) out += `^{${joinRole(sups)}}`
  if (subs.length) out += `_{${joinRole(subs)}}`
  return out
}

function joinRole(list) {
  const sorted = [...list].sort((a, b) => a.x - b.x)
  let out = '', prevEnd = null
  for (const it of sorted) {
    const s = it.s.trim()
    if (!s) continue
    if (prevEnd !== null && it.x - prevEnd >= Math.max(1.2, it.h * 0.22)) out += ' '
    out += s
    prevEnd = it.x + it.w
  }
  return out
}

// Whole document. pages: [{ page, items, figures }] or [{ page, text }] ->
// one string with page markers so the authoring agent can cite the printed
// page of every question.
export function transcribePdfPages(pages) {
  const parts = ['# PDF 版面转写（按页、按行；保留上下标与公式符号；[原卷图 assets/…] 是原卷图形文件）']
  for (const pdfPage of pages ?? []) {
    const text = typeof pdfPage.text === 'string' ? pdfPage.text : transcribePdfPage(pdfPage.items, { page: pdfPage.page, figures: pdfPage.figures }).text
    if (!text.trim()) continue
    parts.push(`\n===== 第 ${pdfPage.page} 页 =====\n${text}`)
  }
  return parts.join('\n')
}
