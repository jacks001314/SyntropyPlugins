// Browser side of PDF exam uploads: turn an uploaded PDF into the layout
// transcript + original figures the authoring agent reads.
//
// pdf.js (bundled under ui/pdfjs, loaded from the plugin itself, no network)
// gives every glyph run with its position and the page's image operators with
// their transform. We rebuild formulas (pdf-layout.js), crop each embedded
// figure from a rendered page into assets/fig-pN-M.jpg and store transcript +
// figures in the exam work directory through teacher.dsh.

import { transcribePdfPage } from '../core/pdf-layout.js'
import { loadPdfjs, HostCMapReaderFactory } from './book.js'
import { base64OfBlob } from './api.js'

const FILE_PART_BYTES = 1024 * 1024
const RENDER_SCALE = 2
const FIGURE_MARGIN = 6

async function readFilePart(api, examId, stored, from, to) {
  const result = await api.call('assessment/file-part', { examId, stored, from, to })
  const raw = String(result?.data ?? '')
  if (!raw) throw new Error('读取 PDF 原件失败，请重新上传')
  const binary = atob(raw)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i += 1) out[i] = binary.charCodeAt(i)
  return { bytes: out, total: Number(result.total) || 0 }
}

// Assemble the PDF bytes: the freshly chosen File when available, otherwise
// the preserved original in the exam work directory, read in bridge-safe parts.
async function pdfBytes({ api, examId, file, localFile }) {
  if (localFile) return new Uint8Array(await localFile.arrayBuffer())
  const first = await readFilePart(api, examId, file.stored, 0, FILE_PART_BYTES)
  const total = first.total || file.sizeBytes || first.bytes.length
  const chunks = [first.bytes]
  let got = first.bytes.length
  while (got < total) {
    const part = await readFilePart(api, examId, file.stored, got, Math.min(total, got + FILE_PART_BYTES))
    if (!part.bytes.length) break
    chunks.push(part.bytes)
    got += part.bytes.length
  }
  const all = new Uint8Array(got)
  let at = 0
  for (const chunk of chunks) { all.set(chunk, at); at += chunk.length }
  return all
}

const OPS_CACHE = new Map()
function opNames(pdfjs) {
  if (!OPS_CACHE.has(pdfjs)) {
    const inv = {}
    for (const [name, code] of Object.entries(pdfjs.OPS)) inv[code] = name
    OPS_CACHE.set(pdfjs, inv)
  }
  return OPS_CACHE.get(pdfjs)
}

function multiply(m, n) {
  return [
    m[0] * n[0] + m[1] * n[2], m[0] * n[1] + m[1] * n[3],
    m[2] * n[0] + m[3] * n[2], m[2] * n[1] + m[3] * n[3],
    m[4] * n[0] + m[5] * n[2] + n[4], m[4] * n[1] + m[5] * n[3] + n[5],
  ]
}

// Embedded raster images on a page, in PDF user-space points (y up).
function pageFigures(pdfjs, opList) {
  const names = opNames(pdfjs)
  const inv = names
  let ctm = [1, 0, 0, 1, 0, 0]
  const stack = []
  const out = []
  for (let i = 0; i < opList.fnArray.length; i += 1) {
    const name = inv[opList.fnArray[i]]
    const args = opList.argsArray[i]
    if (name === 'save') stack.push(ctm.slice())
    else if (name === 'restore') ctm = stack.pop() || [1, 0, 0, 1, 0, 0]
    else if (name === 'transform') ctm = multiply(args, ctm)
    else if (name === 'paintImageXObject' || name === 'paintImageXObjectRepeat' || name === 'paintInlineImageXObject' || name === 'paintImageMaskXObject') {
      const xs = [], ys = []
      for (const [ux, uy] of [[0, 0], [1, 0], [0, 1], [1, 1]]) {
        xs.push(ctm[0] * ux + ctm[2] * uy + ctm[4])
        ys.push(ctm[1] * ux + ctm[3] * uy + ctm[5])
      }
      const x = Math.min(...xs), y = Math.min(...ys)
      const w = Math.max(...xs) - x, h = Math.max(...ys) - y
      // Skip bullets / tiny marks, the QR/branding stamp in the top-right
      // corner and full-page scans (those cannot be cropped per question).
      if (w < 8 || h < 8) continue
      if (w > 50 && w < 90 && h > 50 && h < 90 && x > 480 && y < 110) continue
      out.push({ x, y, w, h, index: out.length + 1 })
    }
  }
  return out
}

async function cropFigure(page, viewport, fig, quality = 0.88) {
  const scale = viewport.scale
  const pageHeight = viewport.viewBox[3]
  const m = FIGURE_MARGIN
  const left = Math.max(0, Math.floor((fig.x - m) * scale))
  const right = Math.max(left + 8, Math.ceil((fig.x + fig.w + m) * scale))
  const bottomY = Math.min(pageHeight, fig.y + fig.h + m)
  const topY = Math.max(0, fig.y - m)
  const top = Math.max(0, Math.floor((pageHeight - bottomY) * scale))
  const bottom = Math.min(Math.ceil(viewport.height), Math.ceil((pageHeight - topY) * scale))
  const width = Math.max(1, right - left)
  const height = Math.max(1, bottom - top)
  const full = document.createElement('canvas')
  full.width = Math.ceil(viewport.width)
  full.height = Math.ceil(viewport.height)
  const ctx = full.getContext('2d', { alpha: false })
  ctx.fillStyle = '#ffffff'
  ctx.fillRect(0, 0, full.width, full.height)
  await page.render({ canvasContext: ctx, viewport, background: '#ffffff' }).promise
  const cropped = document.createElement('canvas')
  cropped.width = Math.min(width, full.width - left)
  cropped.height = Math.min(height, full.height - top)
  const cctx = cropped.getContext('2d', { alpha: false })
  cctx.fillStyle = '#ffffff'
  cctx.fillRect(0, 0, cropped.width, cropped.height)
  cctx.drawImage(full, left, top, cropped.width, cropped.height, 0, 0, cropped.width, cropped.height)
  for (const q of [quality, 0.8, 0.7]) {
    const blob = await new Promise(resolve => cropped.toBlob(resolve, 'image/jpeg', q))
    if (!blob) continue
    if (blob.size <= 380 * 1024) return { blob }
  }
  throw new Error('原卷图形裁剪后超过 512 KB，无法保存')
}

// Transcribe one stored PDF and persist its layout + figures for the exam.
// onProgress({ page, pages, stage }) reports progress to the setup page.
export async function prepareExamPdf({ api, examId, file, localFile, onProgress }) {
  const pdfjs = await loadPdfjs()
  const data = await pdfBytes({ api, examId, file, localFile })
  const loadingTask = pdfjs.getDocument({
    data,
    disableFontFace: true,
    useSystemFonts: false,
    useWorkerFetch: false,
    CMapReaderFactory: HostCMapReaderFactory,
    enableXfa: false,
    verbosity: 0,
  })
  let doc
  try {
    doc = await loadingTask.promise
  } catch (error) {
    throw new Error(`PDF 解析失败：${error?.message || error}`)
  }
  const transcript = ['# PDF 版面转写（按页、按行；保留上下标与公式符号；[原卷图 assets/…] 是原卷图形文件）']
  try {
    for (let number = 1; number <= doc.numPages; number += 1) {
      onProgress?.({ stage: 'transcribe', page: number, pages: doc.numPages })
      const page = await doc.getPage(number)
      const viewport = page.getViewport({ scale: RENDER_SCALE })
      const text = await page.getTextContent({ disableNormalization: true })
      const opList = await page.getOperatorList()
      const figures = pageFigures(pdfjs, opList)
      for (const fig of figures) fig.name = `fig-p${number}-${fig.index}.jpg`
      const { text: body } = transcribePdfPage(text.items, { page: number, figures })
      if (figures.length) {
        for (const fig of figures) {
          onProgress?.({ stage: 'figure', page: number, pages: doc.numPages, figure: fig.name })
          const { blob } = await cropFigure(page, viewport, fig)
          const base64 = await base64OfBlob(blob)
          await api.call('assessment/save-asset', { examId, name: fig.name, base64 })
        }
      }
      if (body.trim()) transcript.push(`\n===== 第 ${number} 页 =====\n${body}`)
      page.cleanup()
    }
  } finally {
    await Promise.resolve(loadingTask.destroy()).catch(() => undefined)
  }
  onProgress?.({ stage: 'save', page: doc.numPages, pages: doc.numPages })
  return api.call('assessment/save-layout', { examId, stored: file.stored, text: transcript.join('\n') })
}

// In-memory cache of figure data URLs per exam, so setup/sitting/report reuse
// one asset call per figure.
const assetCache = new Map()
export async function loadExamAsset(api, examId, mediaPath) {
  const name = String(mediaPath ?? '').replace(/^assets\//u, '')
  if (!name) return ''
  const key = `${examId}/${name}`
  if (!assetCache.has(key)) {
    assetCache.set(key, api.call('assessment/asset', { examId, name }).then(result => {
      const mime = result?.mime || 'image/jpeg'
      return result?.data ? `data:${mime};base64,${result.data}` : ''
    }).catch(error => { assetCache.delete(key); throw error }))
  }
  return assetCache.get(key)
}

export function resetExamAssetCache() { assetCache.clear() }