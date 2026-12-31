// Browser side of the RPC channel, plus job polling: long generations return
// a job; we poll it (DSH has no push for plugins) and hand over streamed
// partial results — lesson steps — as soon as they exist.

export const CHANNEL = '/aha-tutor'
const POLL_MS = 650

export class ApiError extends Error {
  constructor(code, message) {
    super(message)
    this.name = 'ApiError'
    this.code = code
  }
}

export function createApi(rpc) {
  async function call(endpoint, payload = {}) {
    let response
    try {
      response = await rpc.call(CHANNEL, endpoint, payload ?? {})
    } catch (error) {
      throw new ApiError('connection', error?.message || 'Connection to DSH failed')
    }
    if (!response?.ok) throw new ApiError(response?.error?.code ?? 'failed', response?.error?.message ?? 'Request failed')
    return response.value
  }

  // Accepts either a finished value or { job }. Resolves with the job result.
  // Aborting `signal` only stops watching: the job keeps running on the host
  // (a screen that is left must not throw away minutes of generation), and
  // returning to the screen picks it up again. cancel() stops it for real.
  async function follow(valueOrJob, { onPartial, onProgress, onPreview, signal } = {}) {
    const job = valueOrJob?.job
    if (!job) return valueOrJob
    let since = 0
    let current = job
    for (;;) {
      if (current.partial?.length) {
        onPartial?.(current.partial, since)
        since += current.partial.length
      }
      if (current.progress) onProgress?.(current.progress)
      if (current.preview) onPreview?.(current.preview, current)
      if (current.status === 'done') return current.result
      if (current.status === 'cancelled' || signal?.aborted) throw new ApiError('cancelled', 'cancelled')
      if (current.status === 'failed') throw new ApiError(current.error?.code ?? current.status, current.error?.message ?? current.status)
      if (current.status === 'missing') throw new ApiError('missing', 'The task was lost; try again')
      await new Promise(resolve => { setTimeout(resolve, POLL_MS) })
      current = await call('job/get', { id: job.id, since })
    }
  }

  async function run(endpoint, payload, options) {
    return follow(await call(endpoint, payload), options)
  }

  // Stop a host job (the learner pressed cancel, or replaced it).
  function cancel(jobOrId) {
    const id = typeof jobOrId === 'string' ? jobOrId : jobOrId?.id
    return id ? call('job/cancel', { id }).catch(() => undefined) : Promise.resolve()
  }

  return { call, follow, run, cancel }
}

// The scope of a question about a board (lesson/ask, lesson/reexplain,
// lesson/correct). A board that came from a job also names it: while the
// board is still being written, the host answers from the steps written so far.
export function boardScope(scope, stream) {
  return stream?.id ? { ...scope, jobId: stream.id } : scope
}

// Read a File as base64 without blowing the stack on large inputs.
export function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(reader.error ?? new Error('read failed'))
    reader.onload = () => {
      const result = String(reader.result ?? '')
      resolve(result.slice(result.indexOf(',') + 1))
    }
    reader.readAsDataURL(file)
  })
}

// The platform app bridge caps one teacher.dsh request at 1 MiB, so a file is
// sent as several base64 chunks instead of one call. Each chunk stays far
// below the cap after JSON quoting: 512 KiB of bytes -> 683 KiB of base64.
export const UPLOAD_CHUNK_BYTES = 512 * 1024
export const UPLOAD_MAX_BYTES = 200 * 1024 * 1024

export function base64OfBlob(blob) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(reader.error ?? new Error('read failed'))
    reader.onload = () => {
      const result = String(reader.result ?? '')
      resolve(result.slice(result.indexOf(',') + 1))
    }
    reader.readAsDataURL(blob)
  })
}

// Send a file through the chunked upload endpoints (upload/begin ->
// upload/chunk * N -> upload/commit) and resolve with the material. Falls
// back to the one-shot material/upload when the host advertises no chunked
// endpoints, so an older plugin build still works with this page.
export async function uploadFileInChunks(api, file, { name = file.name, folderId = null } = {}) {
  if (!file || !file.size) throw new ApiError('invalid', '文件是空的，传不上来')
  if (file.size > UPLOAD_MAX_BYTES) throw new ApiError('too-large', 'The file is larger than 200 MB')
  let begin
  try {
    begin = await api.call('upload/begin', { name, size: file.size, chunkBytes: UPLOAD_CHUNK_BYTES, folderId })
  } catch (failure) {
    if (failure?.code === 'aha-tutor/unsupported' || failure?.code === 'unsupported') {
      return (await api.follow(await api.call('material/upload', { name, base64: await fileToBase64(file), folderId }))).material
    }
    throw failure
  }
  const uploadId = begin.uploadId
  const chunkCount = begin.chunkCount
  const chunkBytes = begin.chunkBytes
  try {
    for (let index = 0; index < chunkCount; index += 1) {
      const start = index * chunkBytes
      const end = Math.min(file.size, start + chunkBytes)
      const base64 = await base64OfBlob(file.slice(start, end))
      await api.call('upload/chunk', { uploadId, index, base64 })
    }
  } catch (failure) {
    await api.call('upload/abort', { uploadId }).catch(() => undefined)
    throw failure
  }
  return (await api.follow(await api.call('upload/commit', { uploadId }))).material
}

// A learner-visible title as a download name: no path separators or
// characters Windows refuses, at most 60 characters.
export function downloadName(title, fallback = 'aha') {
  return String(title ?? '').replace(/[<>:"/\\|?*\u0000-\u001f]/gu, ' ').replace(/\s+/gu, ' ').trim().slice(0, 60).trim() || fallback
}

export function downloadText(fileName, textValue, mime = 'application/json') {
  const url = URL.createObjectURL(new Blob([textValue], { type: `${mime};charset=utf-8` }))
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = fileName
  document.body.append(anchor)
  anchor.click()
  anchor.remove()
  setTimeout(() => URL.revokeObjectURL(url), 5000)
}

export function downloadBlob(fileName, blob) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = fileName
  document.body.append(anchor)
  anchor.click()
  anchor.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10000)
}
