import { useEffect, useRef, useState } from 'react'
import { errorText, request } from './api'
import type { VoiceSettings } from './preferences'
import { say } from './text'
import { toast } from './Toast'

export interface VoiceEngine {
  supported: boolean; has_cuda: boolean; gpu_name: string; vram_mb: number
  effective_language: string; recommended_model: string
  models: {id: string; size_mb: number; english_only: boolean; downloaded: boolean}[]
  installed: boolean; accelerator: string; model: string; disk_bytes: number; language_mismatch: boolean
  running: boolean; starting: boolean; port: number; last_error: string
  installing: boolean; stage: string; downloaded_bytes: number; total_bytes: number; error: string
  mode: 'managed' | 'custom' | 'none'
}

/** The speech engine of this PC, read again while it installs, and the model to install: the one there is or the best for
 * the language, until the person picks another. */
export type EngineControl = ReturnType<typeof useVoiceEngine>
export function useVoiceEngine(settings: VoiceSettings | undefined) {
  const [engine, setEngine] = useState<VoiceEngine>(), [model, setModel] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState('')
  const picked = useRef(false)
  useEffect(() => {
    let alive = true, timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const next = await request<VoiceEngine>('/api/voice/engine')
        if (!alive) return
        setEngine(next)
        if (!picked.current) setModel(next.installed && !next.language_mismatch ? next.model : next.recommended_model)
        if (next.installing) timer = setTimeout(() => void refresh(), 500)
      } catch (e) { if (alive) setError(errorText(e)) }
    }
    void refresh()
    return () => { alive = false; clearTimeout(timer) }
  }, [settings, busy])
  async function run(action: 'install' | 'cancel' | 'start' | 'stop' | 'test' | 'delete', body = {}) {
    setBusy(true); setError('')
    try {
      await request(action === 'test' ? '/api/voice/test' : '/api/voice/engine' + (action === 'delete' ? '' : '/' + action), body, undefined, action === 'delete' ? 'DELETE' : 'POST')
      if (action === 'test') toast(say('연결되었습니다'))
    } catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  return {engine, model, busy, error, run, pick: (id: string) => { picked.current = true; setModel(id) }}
}
