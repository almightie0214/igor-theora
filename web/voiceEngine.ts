import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import type { VoiceSettings } from './preferences'
import { say } from './text'
import { toast } from './Toast'

export interface VoiceEngine {
  supported: boolean; effective_language: string; previous: boolean
  installed: boolean; size_bytes: number; disk_bytes: number; language_mismatch: boolean
  running: boolean; starting: boolean; last_error: string
  installing: boolean; stage: string; downloaded_bytes: number; total_bytes: number; error: string
  mode: 'managed' | 'custom' | 'none'
}

/** The local speech engine, read again while it installs. */
export type EngineControl = ReturnType<typeof useVoiceEngine>
export function useVoiceEngine(settings: VoiceSettings | undefined) {
  const [engine, setEngine] = useState<VoiceEngine>(), [busy, setBusy] = useState(false), [error, setError] = useState('')
  useEffect(() => {
    let alive = true, timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const next = await request<VoiceEngine>('/api/voice/engine')
        if (!alive) return
        setEngine(next)
        if (next.installing) timer = setTimeout(() => void refresh(), 500)
      } catch (e) { if (alive) setError(errorText(e)) }
    }
    void refresh()
    return () => { alive = false; clearTimeout(timer) }
  }, [settings, busy])
  async function run(action: 'install' | 'cancel' | 'start' | 'stop' | 'test' | 'delete') {
    setBusy(true); setError('')
    try {
      await request(action === 'test' ? '/api/voice/test' : '/api/voice/engine' + (action === 'delete' ? '' : '/' + action), {}, undefined, action === 'delete' ? 'DELETE' : 'POST')
      if (action === 'test') toast(say('연결되었습니다'))
    } catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  return {engine, busy, error, run}
}
