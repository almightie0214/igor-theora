import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import type { VoiceSettings } from './preferences'

/** What reads answers aloud on this PC, as its server tells it. */
export interface Speaker {
  supported: boolean; installed: boolean
  voice: string; voices: string[]
  size_bytes: number; disk_bytes: number; last_error: string
  installing: boolean; stage: string; downloaded_bytes: number; total_bytes: number; error: string
}
/** The choice that leaves the reading to what each device brings. */
export const deviceVoice = 'device'

/** The voice of this PC, read again while it is downloaded. */
export function useSpeaker(settings: VoiceSettings | undefined) {
  const [speaker, setSpeaker] = useState<Speaker>(), [busy, setBusy] = useState(false), [error, setError] = useState('')
  useEffect(() => {
    let alive = true, timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const next = await request<Speaker>('/api/voice/speaker')
        if (!alive) return
        setSpeaker(next)
        if (next.installing) timer = setTimeout(() => void refresh(), 500)
      } catch (e) { if (alive) setError(errorText(e)) }
    }
    void refresh()
    return () => { alive = false; clearTimeout(timer) }
  }, [settings, busy])
  async function run(action: 'install' | 'cancel' | 'delete') {
    setBusy(true); setError('')
    try { await request('/api/voice/speaker' + (action === 'delete' ? '' : '/' + action), {}, undefined, action === 'delete' ? 'DELETE' : 'POST') }
    catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  return {speaker, busy, error, run}
}
