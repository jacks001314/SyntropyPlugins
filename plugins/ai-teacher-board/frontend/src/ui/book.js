// The PDF reader of the plugin app: pdf.js (bundled under ui/pdfjs, no
// network) draws the original pages, so formulas, figures, tables and the
// printed layout come back exactly as the file has them. The bytes never
// travel through the bridge in one piece: a book is a *range request*
// transport that asks the host for slices (material/original-part).
//
// The reader lives in this file only; PageView decides when to show a page
// rendered like this, and when the text layer is the better answer.

let pdfjsPromise = null
let workerUrl = null

// A photo in the library, as an address for <img>. Photos are not kept as
// files on this platform (only their text), so there is nothing to show.
export const photoUrl = _id => ''

export function pdfjsAvailable() {
  return typeof window !== 'undefined' && typeof Worker === 'function'
}

// Loads pdf.js from the view's own directory. The bundle is an ES module;
// the worker is a classic module worker created from the same directory.
export function loadPdfjs() {
  if (!pdfjsPromise) {
    const base = new URL('./pdfjs/', document.baseURI)
    workerUrl ??= new URL('pdf.worker.min.js', base).href
    pdfjsPromise = import(/* @vite-ignore */ new URL('pdf.min.js', base).href).then(pdfjs => {
      pdfjs.GlobalWorkerOptions.workerSrc = workerUrl
      return pdfjs
    }).catch(error => {
      pdfjsPromise = null
      throw error
    })
  }
  return pdfjsPromise
}

import { quoteSpots } from '../core/pages.js'

// A tiny cache of files read in slices: pdf.js asks again for the same
// ranges when a page is drawn twice (zoom, turn back), a slice is a 1 MB+
// bridge call, so a few are kept per open book.
// Every host part is at most 2 MiB of raw bytes: the response travels as one
// supervisor frame capped at 4 MiB, and base64 turns 2 MiB into ~2.7 MiB.
const ORIGINAL_SLICE_BYTES = 2 * 1024 * 1024

// Reads bytes [from, to) of a material's original PDF through the host.
// `api.call` already resolves with the value, so the response is {data,...}.
export async function readPart(api, id, from, to, { signal } = {}) {
  if (signal?.aborted) throw Object.assign(new Error('cancelled'), { code: 'cancelled' })
  const result = await api.call('material/original-part', { id, from, to })
  if (signal?.aborted) throw Object.assign(new Error('cancelled'), { code: 'cancelled' })
  const raw = String(result?.data ?? '')
  if (!raw) throw Object.assign(new Error('The file could not be read'), { code: 'original-gone' })
  const binary = atob(raw)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i += 1) out[i] = binary.charCodeAt(i)
  return out
}

// CMaps for legacy CJK encodings (GBK, Big5, Shift-JIS, Korean...). The
// platform's CSP allows scripts from 'self' but blocks fetch/XHR, so a CMap
// is wrapped as a tiny generated ES module (see scripts/pack-pdfjs-data.mjs)
// and imported, which is a script load the CSP permits. The data is the
// packed .bcmap binary, base64 encoded inside the module.
const cmapModules = new Map()
async function importCmapModule(name) {
  if (!cmapModules.has(name)) {
    const url = new URL(`./pdfjs/cmaps/${name}.bcmap.js`, document.baseURI).href
    cmapModules.set(name, import(/* @vite-ignore */ url).then(module => module.default || '').catch(error => {
      cmapModules.delete(name)
      throw error
    }))
  }
  return cmapModules.get(name)
}
function base64ToBytes(raw) {
  const binary = atob(raw)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i += 1) out[i] = binary.charCodeAt(i)
  return out
}
export class HostCMapReaderFactory {
  constructor({ baseUrl, isCompressed = true } = {}) {
    this.baseUrl = baseUrl
    this.isCompressed = isCompressed
  }
  async fetch({ name } = {}) {
    if (!name) throw new Error('CMap name must be specified.')
    const encoded = await importCmapModule(name)
    return { cMapData: base64ToBytes(encoded), isCompressed: true }
  }
}

// Opens the kept PDF of a material. bytes: size of the file (for pdf.js);
// api/t: the app's API and translator; returns the same shape as the
// original DSH reader: { pages, draw(number, host, {width, zoom, quote}),
// picture(number), close() }.
export async function openBook({ id, bytes, api, t }) {
  const pdfjs = await loadPdfjs()
  const base = new URL('./pdfjs/', document.baseURI)
  const abort = new AbortController()
  const closing = { stopped: false }
  const sliceSize = ORIGINAL_SLICE_BYTES

  // Range transport: pdf.js asks for ranges and we answer from the host.
  const asks = new Map()
  const fetchRange = (from, to) => {
    const key = from + ':' + to
    if (!asks.has(key)) {
      asks.set(key, readPart(api, id, from, to, { signal: abort.signal }).then(data => data, error => {
        asks.delete(key)
        throw error
      }))
    }
    return asks.get(key)
  }
  // Cache whole slices, so zooming and returning to a page never re-reads.
  const sliceCache = new Map()
  const readSlice = async (index, start) => {
    if (!sliceCache.has(index)) {
      const raw = await fetchRange(start, Math.min(bytes, start + sliceSize))
      // Join into one stable copy: pdf.js keeps the buffer it is given.
      const sized = new Uint8Array(Math.min(bytes, start + sliceSize) - start)
      sized.set(raw.subarray(0, sized.length))
      sliceCache.set(index, sized)
    }
    return sliceCache.get(index)
  }
  class HostRange extends pdfjs.PDFDataRangeTransport {
    requestDataRange(from, to) {
      // pdf.js can ask for a range wider than one bridge response; answer in
      // slices rather than allocating a giant base64 string.
      const startSlice = Math.floor(from / sliceSize)
      const endSlice = Math.floor((Math.max(to, from + 1) - 1) / sliceSize)
      ;(async () => {
        if (startSlice === endSlice) {
          const slice = await readSlice(startSlice, startSlice * sliceSize)
          this.onDataRange(from, slice.subarray(from - startSlice * sliceSize, to - startSlice * sliceSize))
          return
        }
        const out = new Uint8Array(to - from)
        let written = 0
        for (let index = startSlice; index <= endSlice; index += 1) {
          const start = index * sliceSize
          const slice = await readSlice(index, start)
          const fromIn = Math.max(from, start) - start
          const toIn = Math.min(to, start + slice.length) - start
          out.set(slice.subarray(fromIn, toIn), written)
          written += toIn - fromIn
        }
        this.onDataRange(from, out.subarray(0, written))
      })().catch(() => { /* closing or a failed read is handled by pdf.js */ })
    }
  }
  const transport = new HostRange(bytes, null)
  const loadingTask = pdfjs.getDocument({
    range: transport,
    rangeChunkSize: 256 * 1024,
    disableAutoFetch: true,
    disableStream: true,
    // The platform serves app documents with `connect-src 'none'`, so pdf.js
    // must not fetch its CMap or standard-font tables with XHR/fetch (that is
    // blocked). disableFontFace makes the renderer paint glyph outlines with
    // canvas paths, so the rasterized page is independent of font loading:
    // no standardFontDataUrl is needed, and every typeface is drawn exactly
    // as embedded in the PDF. CMaps are still needed for legacy CJK encodings;
    // they are loaded with a dynamic import of a generated JS module (script,
    // not a network connection) through HostCMapReaderFactory below.
    disableFontFace: true,
    useSystemFonts: false,
    useWorkerFetch: false,
    CMapReaderFactory: HostCMapReaderFactory,
    enableXfa: false,
    maxImageSize: 100_000_000,
    verbosity: 0,
  })
  const close = () => {
    closing.stopped = true
    abort.abort()
    Promise.resolve(loadingTask.destroy()).catch(() => undefined)
  }
  let doc
  try {
    doc = await loadingTask.promise
  } catch (error) {
    close()
    const failure = Object.assign(new Error(error?.message || 'The PDF could not be opened'), { code: 'original-unread' })
    throw failure
  }

  const newCanvas = (width, height) => Object.assign(document.createElement('canvas'), { width: Math.max(1, Math.round(width)), height: Math.max(1, Math.round(height)) })
  // Pages drawn last keep their drawing instructions for turning back.
  const recent = []
  const touch = number => {
    const at = recent.indexOf(number)
    if (at >= 0) recent.splice(at, 1)
    recent.push(number)
    while (recent.length > 3) doc.getPage(recent.shift()).then(page => page.cleanup()).catch(() => undefined)
  }

  // Draws one page into host. width: CSS pixels the page should span; zoom:
  // reader zoom; quote: optional text to highlight (text layer marks).
  function draw(number, host, { width, zoom = 1 }) {
    let stopped = false
    let running = null
    const done = (async () => {
      const page = await doc.getPage(number)
      if (stopped || closing.stopped) return null
      touch(number)
      const paper = page.getViewport({ scale: 1 })
      const fit = width / paper.width
      const viewport = page.getViewport({ scale: fit * zoom })
      const ratio = Math.min(window.devicePixelRatio || 1, Math.sqrt(24_000_000 / Math.max(1, viewport.width * viewport.height)))
      const canvas = newCanvas(viewport.width * ratio, viewport.height * ratio)
      const sheet = document.createElement('div')
      sheet.className = 'aha-pageSheet'
      // pdf.js sizes its text layer from --scale-factor; the stylesheet's
      // aha-pageText rules do the rest (transparent words over the picture).
      sheet.style.setProperty('--scale-factor', String(viewport.scale))
      sheet.style.width = `${Math.round(viewport.width)}px`
      sheet.style.height = `${Math.round(viewport.height)}px`
      const text = document.createElement('div')
      text.className = 'aha-pageText'
      sheet.append(canvas, text)
      host.replaceChildren(sheet)
      running = page.render({ canvasContext: canvas.getContext('2d'), viewport, transform: ratio !== 1 ? [ratio, 0, 0, ratio, 0, 0] : undefined, background: 'rgb(255,255,255)' })
      await running.promise
      if (stopped || closing.stopped) return null
      // The selectable text layer over the picture: pdf.js needs it for
      // copying a page and for a question about selected words. A page
      // without text still shows its picture.
      let marks = []
      try {
        const layer = new pdfjs.TextLayer({
          textContentSource: page.streamTextContent({ includeMarkedContent: true, disableNormalization: true }),
          container: text,
          viewport,
        })
        running = layer
        await layer.render()
        if (quote) marks = markQuote(sheet, layer, quote)
      } catch { /* text layer is optional */ }
      if (stopped || closing.stopped) return null
      return { marks }
    })()
    return { done: done.catch(error => { if (stopped || closing.stopped) return null; throw error }), stop: () => { stopped = true; try { running?.cancel?.() } catch { /* ignore */ } } }
  }

  // The page as base64 JPEG, for a question that asks the teacher.
  async function picture(number) {
    const page = await doc.getPage(number)
    const base = page.getViewport({ scale: 1 })
    const viewport = page.getViewport({ scale: Math.min(1.5, 1100 / base.width) })
    const canvas = newCanvas(viewport.width, viewport.height)
    await page.render({ canvasContext: canvas.getContext('2d'), viewport, background: 'rgb(255,255,255)' }).promise
    return canvas.toDataURL('image/jpeg', 0.8).replace(/^[^,]*,/u, '')
  }

  return { pages: doc.numPages, draw, picture, close }
}

// Marks a quote on a drawn page: the words are in the transparent text layer.
function markQuote(sheet, layer, quote) {
  const base = sheet.getBoundingClientRect()
  const marks = []
  for (const { run, from, to } of quoteSpots(layer.textContentItemsStr, quote)) {
    const node = layer.textDivs[run]?.firstChild
    if (!node) continue
    const range = document.createRange()
    range.setStart(node, Math.min(from, node.length))
    range.setEnd(node, Math.min(to, node.length))
    for (const rect of range.getClientRects()) {
      const mark = document.createElement('div')
      mark.className = 'aha-pageMark'
      Object.assign(mark.style, { left: `${rect.left - base.left}px`, top: `${rect.top - base.top}px`, width: `${rect.width}px`, height: `${rect.height}px` })
      marks.push(mark)
    }
  }
  sheet.querySelector('canvas').after(...marks)
  return marks
}
