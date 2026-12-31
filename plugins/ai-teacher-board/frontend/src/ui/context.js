import { useCallback, useEffect, useMemo, useRef, useState } from 'react'

import { ApiError, createApi } from './api.js'
import { usePersistentState } from './hooks.js'
import { cloudVoiceOf, createSpeech } from './speech.js'

export const ROUTE_EVENT = 'aha-tutor:navigate'
export const ROUTE_KEY = 'aha-tutor:route'
export const SETTINGS_CHANNEL = 'aha-tutor:settings'

async function updatedVersion(_api, info) {
  if (info?.updatedTo !== undefined || !info?.version) return info?.updatedTo ?? null
  return null
}

export function useAppValue({ rpc, t, language, dsh, fullPage = false, navigate = () => undefined, back = () => undefined }) {
  const api = useMemo(() => createApi(rpc), [rpc])
  const speech = useMemo(() => createSpeech({ fetchAudio: text => fetchSpeech(api, text) }), [api])
  useEffect(() => () => speech.dispose(), [speech])
  const [hostSettings, setHostSettings] = useState({})
  const [voiceId, keepVoiceId] = usePersistentState('voice', '')
  const [textSize, keepTextSize] = usePersistentState('text-size', 'standard')
  const channel = useRef(null)
  const [updatedTo, setUpdatedTo] = useState(null)
  const [toastText, setToastText] = useState(null)
  const toastTimer = useRef(null)
  const toast = useCallback(message => {
    setToastText(message)
    clearTimeout(toastTimer.current)
    toastTimer.current = setTimeout(() => setToastText(null), 3600)
  }, [])
  const reloadSettings = useCallback(() => api.call('settings/get').then(value => {
    speech.configure({ cloudVoice: cloudVoiceOf(value) })
    setHostSettings(value)
    if (typeof value?.textSize === 'string') keepTextSize(value.textSize)
  }).catch(() => undefined), [api, speech, keepTextSize])
  useEffect(() => {
    if (typeof BroadcastChannel !== 'function') return undefined
    const open = new BroadcastChannel(SETTINGS_CHANNEL)
    open.onmessage = event => {
      if (typeof event.data?.voiceId === 'string') keepVoiceId(event.data.voiceId)
      else reloadSettings()
    }
    channel.current = open
    return () => {
      open.close()
      if (channel.current === open) channel.current = null
    }
  }, [reloadSettings, keepVoiceId])
  const settingsSaved = useCallback(async () => {
    await reloadSettings()
    channel.current?.postMessage({})
  }, [reloadSettings])
  const setVoiceId = useCallback(id => {
    keepVoiceId(id)
    channel.current?.postMessage({ voiceId: id })
  }, [keepVoiceId])
  useEffect(() => {
    reloadSettings()
    api.call('app/info', { language }).then(info => (fullPage ? updatedVersion(api, info).then(setUpdatedTo) : undefined)).catch(() => undefined)
  }, [reloadSettings, language, fullPage])
  const settings = useMemo(() => ({ ...hostSettings, voiceId }), [hostSettings, voiceId])
  const value = useMemo(() => ({ api, t, language, speech, settings, setVoiceId, settingsSaved, navigate, back, toast, dsh, updatedTo, setUpdatedTo }), [api, t, language, speech, settings, setVoiceId, settingsSaved, navigate, back, toast, dsh, updatedTo])
  return { value, toastText, textSize }
}

export async function fetchSpeech(api, text) {
  const result = await api.call('tts/speak', { text })
  if (!result?.base64) throw new ApiError('tts-response', 'The speech service returned no usable audio.')
  return { base64: result.base64, mime: result.mime || 'audio/mpeg' }
}

export function useRoute() {
  const [route, setRoute] = usePersistentState('route', { screen: 'home', params: {} })
  const [crashedRoute, setCrashedRoute] = useState(null)
  useEffect(() => {
    if (crashedRoute === route) forgetRoute()
  }, [crashedRoute, route])
  const crashed = useCallback(() => setCrashedRoute(route), [route])
  return { route, setRoute, crashed }
}

export function forgetRoute() {
  try {
    window.localStorage.removeItem(ROUTE_KEY)
  } catch {
    // storage unavailable
  }
}

export function openMainScreen(dsh, screen, params = {}) {
  const route = { screen, params }
  try {
    window.localStorage.setItem(ROUTE_KEY, JSON.stringify(route))
  } catch {
    // storage unavailable
  }
  window.dispatchEvent(new CustomEvent(ROUTE_EVENT, { detail: route }))
  dsh?.selectPanel?.()
}

