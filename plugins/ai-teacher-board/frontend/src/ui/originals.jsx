// Giving a PDF its file back: materials read before 1.27.0 kept only their
// text, so the learner picks the same file again. The host checks that it
// is the same book (host/originals.js); no model reads anything.

import { useRef, useState } from 'react'

import { ApiError, UPLOAD_CHUNK_BYTES, UPLOAD_MAX_BYTES } from './api.js'
import { useApp } from './hooks.js'

// The file is sent in chunks through the same upload session a new material
// uses (upload/begin with mode "original" -> upload/chunk * N ->
// upload/commit), because the platform app bridge refuses one call above
// about 1 MiB. A small file could go in one shot, but one path is simpler.
export async function attachOriginalInChunks(api, id, file) {
  if (!file || !file.size) throw new ApiError('invalid', '文件是空的，传不上来')
  if (file.size > UPLOAD_MAX_BYTES) throw new ApiError('too-large', 'The file is larger than 200 MB')
  const begin = await api.call('upload/begin', { mode: 'original', materialId: id, name: file.name, size: file.size, chunkBytes: UPLOAD_CHUNK_BYTES })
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

async function giveBack(api, id, file) {
  return attachOriginalInChunks(api, id, file)
}

// A button that asks for the file. onDone(material): it is there now;
// onError(error): the file was not taken (null when a new one is tried).
export function AttachOriginal({ id, onDone, onError, size = 'sm', kind }) {
  const { api, t, toast } = useApp()
  const input = useRef(null)
  const [busy, setBusy] = useState(false)
  async function take(event) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (!file) return
    setBusy(true)
    onError?.(null)
    try {
      const material = await giveBack(api, id, file)
      toast(t('originalAdded'))
      onDone?.(material)
    } catch (failure) {
      onError?.(failure)
    } finally {
      setBusy(false)
    }
  }
  return <>
    <button type="button" className="aha-btn" data-size={size} data-kind={kind} disabled={busy} title={t('originalAttachHint')} onClick={() => input.current?.click()}>{busy ? <span className="aha-spinner" /> : null}{t(busy ? 'originalChecking' : 'originalAttach')}</button>
    <input ref={input} type="file" accept="application/pdf,.pdf" hidden aria-hidden="true" tabIndex={-1} onChange={take} />
  </>
}

// "16 MB", "0.4 MB": how much room a file takes, counted as the Finder does.
export function fileSize(bytes) {
  const size = (Number(bytes) || 0) / 1_000_000
  return `${size >= 10 ? Math.round(size) : Math.max(0.1, Math.round(size * 10) / 10)} MB`
}
