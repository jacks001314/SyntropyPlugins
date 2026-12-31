// The Syntropy plugin app has no pdf.js and keeps no PDF file blobs. The host
// reads a PDF's text layer page by page when it is uploaded (material_pages),
// and the reader shows that text instead: openBook resolves to a book object
// whose pages are text-only, so PageView draws the page's words rather than a
// canvas. Callers that need an original file or pdf.js still fail clearly.

import { printedBox, quoteSpots, widerBox } from '../core/pages.js'

// What pdf.js asks for at once, and the most one request to the host takes.
const CHUNK = 256 * 1024
export const PART = 4 * 1024 * 1024
// The small picture of a page its margins are measured on.
const SAMPLE_WIDTH = 160
// Canvas pixels of one page at most; a larger zoom is drawn less sharp.
const MAX_PIXELS = 24_000_000
// How long a page waits for the one facing it to be measured.
const FACING_MS = 300
// Pages whose drawing instructions and pictures are kept for turning back.
const KEPT = 6
// The picture of a page that goes with a raised hand.
const PICTURE_WIDTH = 1100
const PICTURE_QUALITY = 0.8

const UNAVAILABLE = Object.assign(new Error('当前平台尚未开放原始 PDF 文件读取，请在资料库中查看文本内容。'), { code: 'original-unavailable' })

// A photo in the library, as an address for <img>.
export const photoUrl = _id => ''

// The bytes [from, to) of a material's file. Not available on this platform.
export async function readPart(_id, _from, _to) {
  throw UNAVAILABLE
}

async function loadPdfjs(_version) {
  throw UNAVAILABLE
}

const newCanvas = (width, height) => Object.assign(document.createElement('canvas'), { width: Math.max(1, Math.round(width)), height: Math.max(1, Math.round(height)) })

// A PDF of the library, open. id: the material's; bytes: the size of its
// file; version: the pdf.js the host has. Nothing is drawn yet: see draw.
//
// On this platform a book is always text-only. The host keeps the page texts
// (material/place-text) and no file blob, so openBook reports textOnly: true
// and the reader shows the words of the page instead of a rendered page.
export async function openBook({ id, bytes, version }) {
  return {
    pages: 0,
    textOnly: true,
    draw: async () => { throw UNAVAILABLE },
    picture: async () => null,
    close: () => undefined,
  }
}

async function openRenderedBook({ id, bytes, version }) {
  const { pdfjs, worker, address } = await loadPdfjs(version)
  const closing = new AbortController()
  let lost
  const broken = new Promise((_, reject) => { lost = reject })
  broken.catch(() => undefined)
  class Parts extends pdfjs.PDFDataRangeTransport {
    requestDataRange(from, to) {
      // pdf.js would wait for ever for a stretch that never comes.
      readPart(id, from, to, { signal: closing.signal }).then(data => this.onDataRange(from, data), lost)
    }
  }
  const port = new Worker(worker, { type: 'module' })
  port.addEventListener('error', () => lost(new Error('The page reader stopped')))
  const thread = new pdfjs.PDFWorker({ port })
  const task = pdfjs.getDocument({
    range: new Parts(bytes, null),
    worker: thread,
    rangeChunkSize: CHUNK,
    disableAutoFetch: true,
    disableStream: true,
    cMapUrl: address('cmaps/'),
    cMapPacked: true,
    standardFontDataUrl: address('standard_fonts/'),
    wasmUrl: address('wasm/'),
    iccUrl: address('iccs/'),
    enableXfa: false,
    maxImageSize: 100_000_000,
    verbosity: 0,
  })
  const close = () => {
    closing.abort()
    Promise.resolve(task.destroy()).catch(() => undefined).finally(() => {
      thread.destroy()
      port.terminate()
    })
  }
  const settle = promise => Promise.race([promise, broken])
  let doc
  try {
    doc = await settle(task.promise)
  } catch (error) {
    close()
    throw error
  }

  // Pages drawn last keep what it takes to draw them again.
  const recent = []
  const touch = number => {
    const at = recent.indexOf(number)
    if (at >= 0) recent.splice(at, 1)
    recent.push(number)
    while (recent.length > KEPT) doc.getPage(recent.shift()).then(page => page.cleanup()).catch(() => undefined)
  }

  const paint = async (page, canvas, viewport) => settle(page.render({ canvas, viewport, background: 'rgb(255,255,255)', annotationMode: pdfjs.AnnotationMode.ENABLE }).promise)

  // The printed part of a page, measured once.
  const boxes = new Map()
  const boxOf = number => {
    if (!boxes.has(number)) {
      boxes.set(number, (async () => {
        const page = await settle(doc.getPage(number))
        const viewport = page.getViewport({ scale: SAMPLE_WIDTH / page.getViewport({ scale: 1 }).width })
        const canvas = newCanvas(viewport.width, viewport.height)
        await paint(page, canvas, viewport)
        return printedBox(canvas.getContext('2d').getImageData(0, 0, canvas.width, canvas.height).data, canvas.width, canvas.height)
      })())
      boxes.get(number).catch(() => boxes.delete(number))
    }
    return boxes.get(number)
  }
  // Left and right margins are left out alike on the pages seen so far, so
  // the text keeps its size from page to page: the facing page counts too.
  let seen = null
  async function boxFor(number) {
    const facing = number < doc.numPages ? Promise.race([boxOf(number + 1).catch(() => null), new Promise(resolve => { setTimeout(resolve, FACING_MS, null) })]) : null
    const [own, next] = await Promise.all([boxOf(number), facing])
    seen = widerBox(own, seen)
    if (next) seen = widerBox(next, seen)
    return { ...own, left: seen.left, right: seen.right }
  }

  // A page into `host`, as wide as `width` times `zoom` with its margins left
  // out: the picture, the text over it to select and copy, and `quote` marked.
  // A page drawn later replaces it only once it is ready. cancel() stops it.
  function draw(number, host, { width, zoom = 1, quote = '' }) {
    let stopped = false
    let running = null
    const stop = () => {
      stopped = true
      running?.cancel?.()
    }
    const done = (async () => {
      const box = await boxFor(number)
      const page = await settle(doc.getPage(number))
      if (stopped) return null
      touch(number)
      const paper = page.getViewport({ scale: 1 })
      const scale = (width * zoom) / ((box.right - box.left) * paper.width)
      const size = { width: (box.right - box.left) * paper.width * scale, height: (box.bottom - box.top) * paper.height * scale }
      const from = { x: box.left * paper.width * scale, y: box.top * paper.height * scale }
      const sharp = Math.min(window.devicePixelRatio || 1, Math.sqrt(MAX_PIXELS / (size.width * size.height)))
      const canvas = newCanvas(size.width * sharp, size.height * sharp)
      running = page.render({ canvas, viewport: page.getViewport({ scale: scale * sharp, offsetX: -from.x * sharp, offsetY: -from.y * sharp }), background: 'rgb(255,255,255)', annotationMode: pdfjs.AnnotationMode.ENABLE })
      await settle(running.promise)
      if (stopped) return null
      const sheet = document.createElement('div')
      sheet.className = 'aha-pageSheet'
      sheet.style.width = `${size.width}px`
      sheet.style.height = `${size.height}px`
      sheet.style.setProperty('--total-scale-factor', scale)
      const text = document.createElement('div')
      text.className = 'aha-pageText'
      text.style.left = `${-from.x}px`
      text.style.top = `${-from.y}px`
      sheet.append(canvas, text)
      host.replaceChildren(sheet)
      const layer = new pdfjs.TextLayer({ textContentSource: page.streamTextContent({ includeMarkedContent: true, disableNormalization: true }), container: text, viewport: page.getViewport({ scale }) })
      running = layer
      await settle(layer.render())
      if (stopped) return null
      return { marks: quote ? markQuote(sheet, layer, quote) : [] }
    })()
    return { done: done.catch(error => { if (stopped) return null; throw error }), stop }
  }

  // The whole page as base64 JPEG, for the teacher to see.
  async function picture(number) {
    const page = await settle(doc.getPage(number))
    const viewport = page.getViewport({ scale: PICTURE_WIDTH / page.getViewport({ scale: 1 }).width })
    const canvas = newCanvas(viewport.width, viewport.height)
    await paint(page, canvas, viewport)
    return canvas.toDataURL('image/jpeg', PICTURE_QUALITY).replace(/^[^,]*,/u, '')
  }

  return { pages: doc.numPages, draw, picture, close }
}

// Marks a quote on a page just drawn; the marks, in reading order.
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
