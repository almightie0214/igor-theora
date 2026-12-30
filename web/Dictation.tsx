import { useContext, useEffect, useRef, useState } from 'react'
import { Under, useActions } from './actions'
import { errorText, request } from './api'
import { IconButton } from './icons'
import { say } from './text'
import { toast } from './Toast'
import { transcribe, VoiceCapture } from './voiceAudio'

export function Dictation({insert, disabled}: {insert: (text: string) => void; disabled: boolean}) {
  const [state, setState] = useState<'idle' | 'recording' | 'working'>('idle')
  const covered = useContext(Under)
  const capture = useRef<VoiceCapture>(undefined), operation = useRef<AbortController>(undefined), add = useRef(insert)
  add.current = insert
  useEffect(() => () => { operation.current?.abort(); capture.current?.close() }, [])
  useEffect(() => {
    if (covered || disabled) {operation.current?.abort(); operation.current = undefined; capture.current?.close(); setState('idle')}
  }, [covered, disabled])
  async function toggle() {
    if (disabled || covered) return
    if (state === 'recording') { capture.current?.stop(); setState('working'); return }
    if (operation.current) return
    const abort = new AbortController()
    operation.current = abort
    setState('working')
    const fail = (message: string) => {
      if (abort.signal.aborted) return
      capture.current?.close(); operation.current = undefined; setState('idle'); toast(message)
    }
    try {
      const session = await request<{voice?: {url?: string}}>('/api/settings/console', undefined, abort.signal)
      if (!session.voice?.url?.trim()) throw new Error(say('설정에서 음성 서버 주소를 입력하세요.'))
      if (abort.signal.aborted) return
      const mic = new VoiceCapture(blob => {
        mic.close(); setState('working')
        void transcribe(blob, abort.signal).then(text => { if (!abort.signal.aborted && text) add.current(text) }).catch(e => fail(errorText(e))).finally(() => {
          if (!abort.signal.aborted) {operation.current = undefined; setState('idle')}
        })
      }, fail, recording => { if (recording) setState('recording') })
      capture.current = mic
      await mic.open()
    } catch (e) { fail(errorText(e)) }
  }
  useActions({dictate: !disabled && (() => void toggle())})
  const label = state === 'recording' ? say('받아쓰기 끝내기') : state === 'working' ? say('변환 중') : say('받아쓰기')
  return <IconButton name={state === 'recording' ? 'micOff' : 'mic'} label={label} aria-pressed={state === 'recording'} disabled={disabled || state === 'working'} onClick={() => void toggle()}/>
}
