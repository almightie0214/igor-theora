import { useEffect, useRef, useState } from 'react'
import { errorText, request } from './api'
import { language, say } from './text'
import { VoiceCapture, transcribe } from './voiceAudio'
import { wakeCommand, voiceControl } from './voiceWake'
import { VoiceSpeech } from './voiceSpeech'
import type { Target } from './ChatModel'
import type { Attention } from './attention'
import type { View } from './conversation'
import { spokenSummary } from './voiceSpeech'
import { voiceAnswer } from './voiceAnswer'
import { deviceVoice, type Speaker } from './speaker'

export interface VoiceSettings {configured: boolean; wake_word: string; silence_ms: number; speak_reply: boolean; announce_alert: boolean; /** This PC reads and not the device. */ own: boolean}
export interface VoiceContext {conversation: string; project: string; model?: Target | null; mode?: string; planning?: boolean; version: number; settingsVersion: number; refresh: () => void; navigate: (path: string) => void; attention: Record<string, Attention>}
type Phase = 'starting' | 'standby' | 'idle' | 'listening' | 'transcribing' | 'thinking' | 'speaking' | 'confirm'
export const voicePhases: Record<Phase, string> = {starting: say('음성 엔진 시작 중…'), standby: say('호출어 대기'), idle: say('대기'), listening: say('듣는 중'), transcribing: say('변환 중'), thinking: say('생각 중'), speaking: say('말하는 중'), confirm: say('확인 대기')}

export type VoiceController = ReturnType<typeof useVoice>

export function useVoice(context: VoiceContext) {
  const current = useRef(context); current.current = context
  // The latest answer of each conversation that was read or there already, since voice mode started. One that ended while the
  // person was in another conversation is read when they come back.
  const seenReply = useRef(new Map<string, number>())
  const [settled, setSettled] = useState(0) // looks again for an answer that came while something else was done
  const [preview, setPreview] = useState('')
  const [heardText, setHeardText] = useState(''), [addingWake, setAddingWake] = useState(false)
  const [data, setData] = useState<VoiceSettings>(), [phase, setPhase] = useState<Phase>('idle')
  const [active, setActive] = useState(false), [error, setError] = useState(''), [notice, setNotice] = useState('')
  const state = useRef({active: false, phase: 'idle' as Phase, data: undefined as VoiceSettings | undefined})
  state.current = {active, phase, data}
  const captured = useRef<Promise<{context: VoiceContext; pending: string; error?: unknown}>>(undefined), captureRead = useRef<AbortController>(undefined)
  const mic = useRef<VoiceCapture>(undefined), speech = useRef(new VoiceSpeech()), operation = useRef<AbortController>(undefined)
  const waking = useRef<WakeLockSentinel>(undefined), alive = useRef(true), revision = useRef(0), starting = useRef(false)
  const standbyMode = useRef(false), toggleVersion = useRef(0)
  const [waiting, setWaiting] = useState(false)
  // Standby is the person's switch and a call never turns it off. A call lets one utterance through without the name.
  const called = useRef(false), recording = useRef(false), callLimit = useRef<ReturnType<typeof setTimeout>>(undefined)
  function setStandbyMode(value: boolean) {standbyMode.current = value; called.current = false; setWaiting(value)}
  /** An unanswered call ends after 10 seconds without speech, so later talk in the room is not sent. */
  function limitCall() {
    clearTimeout(callLimit.current)
    if (called.current && state.current.phase === 'listening' && !recording.current) callLimit.current = setTimeout(() => {called.current = false; rest()}, 10000)
  }
  /** Takes back what was told, unless something else is told by now. */
  function over(message: string) {setNotice(now => now === message ? '' : now)}
  /** Leaves what asks for nothing long enough to be read. */
  function pass(message: string) {setTimeout(() => over(message), 8000)}
  function askAgain(message: string) {setNotice(message); called.current = standbyMode.current}
  const announce = useRef(new Set<string>())
  function move(next: Phase) {
    state.current.phase = next; setPhase(next)
    mic.current?.hold(document.hidden || ['thinking', 'transcribing', 'speaking'].includes(next))
    limitCall()
  }
  function rest() { move(!state.current.active ? 'idle' : standbyMode.current && !called.current ? 'standby' : 'listening') }
  async function refresh() {
    const serial = ++revision.current
    try {
      const value = await readSettings()
      if (!alive.current || serial !== revision.current) return
      state.current.data = value; setData(value)
      if (!operation.current && state.current.phase !== 'speaking') rest()
    } catch (e) { if (alive.current) setError(errorText(e)) }
  }
  async function wake() {
    const advise = (message: string) => {setNotice(message); pass(message)}
    if (!navigator.wakeLock) return advise(say('이 브라우저는 화면 켜짐 유지를 지원하지 않습니다. 화면을 켜 두세요.'))
    try {
      const lock = await navigator.wakeLock.request('screen')
      if (!state.current.active || document.hidden || !alive.current) {await lock.release(); return}
      await waking.current?.release(); waking.current = lock
    } catch { if (alive.current && state.current.active) advise(say('화면을 켜 두세요. 화면이 꺼지면 듣기가 멈출 수 있습니다.')) }
  }
  function stopSpeech() { speech.current.cancel(); rest() }
  async function speak(text: string) {
    if (state.current.data?.speak_reply === false) {rest(); return}
    move('speaking')
    const failed = await speech.current.speak(text, language, {own: state.current.data?.own, instead: error => setError(say('기기 음성으로 읽습니다. {error}', {error}))})
    if (!alive.current) return
    if (failed) setError(failed)
    if (state.current.phase === 'speaking') rest()
  }
  function pause() {
    setHeardText(''); setNotice(''); setError('')
    toggleVersion.current++
    setStandbyMode(false)
    state.current.active = false; starting.current = false; setActive(false)
    operation.current?.abort(); operation.current = undefined
    captureRead.current?.abort(); captured.current = undefined
    mic.current?.close(); mic.current = undefined
    speech.current.close()
    void waking.current?.release().catch(() => {}); waking.current = undefined
    rest()
    void refresh()
  }
  async function start(wait = false) {
    setStandbyMode(wait)
    if (state.current.active) { if (!operation.current && state.current.phase !== 'speaking') rest(); return }
    if (starting.current) return
    speech.current.unlock()
    if (!state.current.data?.configured) {setStandbyMode(false); setError(say('음성 엔진을 설치하거나 외부 서버를 연결하세요.')); return}
    seenReply.current.clear()
    starting.current = true; setError(''); setNotice('')
    state.current.active = true; setActive(true)
    const capture = new VoiceCapture(blob => void audio(blob), message => {pause(); setError(message)}, on => {recording.current = on; if (on) captureContext(); limitCall()})
    mic.current = capture
    const ready = new AbortController(); operation.current = ready
    move('starting')
    // Its model takes a moment to read. What keeps it from that shows once there is something to say.
    if (state.current.data.own && state.current.data.speak_reply) void request('/api/voice/speaker/start', {}).catch(() => {})
    try {
      const engine = await request<{preview?: boolean}>('/api/voice/ready', {}, ready.signal)
      if (ready.signal.aborted || !state.current.active || !alive.current) return
      operation.current = undefined
      await capture.open(state.current.data!.silence_ms || 1400, engine.preview ? setPreview : undefined)
      if (!state.current.active || !alive.current) {capture.close(); return}
      starting.current = false; rest(); setSettled(n => n + 1); void wake()
    } catch (e) { if (!ready.signal.aborted) {pause(); setError(errorText(e))} }
  }
  function captureContext() {
    captureRead.current?.abort()
    const abort = new AbortController(), at = current.current
    captureRead.current = abort
    captured.current = at.conversation
      ? request<View>('/api/conversations/' + encodeURIComponent(at.conversation) + '?refresh=1', undefined, abort.signal).then(view => ({context:at,pending:view.pending?.id ?? ''}), error => ({context:at,pending:'',error}))
      : Promise.resolve({context:at,pending:''})
  }
  function changedContext(at: VoiceContext) {
    const now = current.current
    return at.conversation !== now.conversation || !at.conversation && (at.project !== now.project || at.mode !== now.mode || at.planning !== now.planning || JSON.stringify(at.model) !== JSON.stringify(now.model))
  }
  async function turn(text: string, abort: AbortController, expected: {context: VoiceContext; pending: string}) {
    if (!text.trim() || abort.signal.aborted) return
    move('thinking')
    const at = expected.context
    if (changedContext(at)) {askAgain(say('대화가 바뀌었습니다. 다시 말씀해 주세요.')); return}
    if (at.conversation) {
      const view = await request<View>('/api/conversations/' + encodeURIComponent(at.conversation) + '?refresh=1', undefined, abort.signal)
      if (abort.signal.aborted) return
      if (changedContext(at)) {askAgain(say('대화가 바뀌었습니다. 다시 말씀해 주세요.')); return}
      seenReply.current.set(at.conversation, latestReply(view))
      if ((view.pending?.id ?? '') !== expected.pending) {askAgain(say('확인 카드가 바뀌었습니다. 다시 확인해 주세요.')); return}
      if (view.pending) {
        const answer = voiceAnswer(text, view.pending, view.mode)
        if (!answer) {askAgain(say('열린 확인 카드에 ‘확인’ 또는 ‘취소’로 답하거나 화면에서 선택하세요')); return}
        await request('/api/conversations/' + encodeURIComponent(at.conversation) + '/asks/' + encodeURIComponent(view.pending.id), answer, abort.signal)
      } else await request('/api/conversations/' + encodeURIComponent(at.conversation) + '/messages', {text, files: []}, abort.signal)
    } else {
      const defaults = await request<{mode:string;model:Target|null}>('/api/conversations/defaults?project=' + encodeURIComponent(at.project), undefined, abort.signal)
      if (abort.signal.aborted) return
      if (changedContext(at)) {askAgain(say('대화가 바뀌었습니다. 다시 말씀해 주세요.')); return}
      const model = at.model ?? defaults.model
      if (!model) throw new Error(say('대화 모델을 고르세요'))
      const made = await request<{id:string}>('/api/conversations', {project:at.project, mode:at.mode || defaults.mode || 'default', planning:at.planning, model, text, files:[]}, abort.signal)
      seenReply.current.set(made.id, 0)
      at.navigate('/c/' + encodeURIComponent(made.id))
    }
    at.refresh()
  }
  async function perform(run: (abort: AbortController) => Promise<void>) {
    if (operation.current) return
    const abort = new AbortController(); operation.current = abort
    setError(''); speech.current.cancel()
    try { await run(abort) }
    catch (e) {if (!abort.signal.aborted && alive.current) setError(errorText(e))}
    finally {
      if (operation.current === abort) {
        operation.current = undefined
        if (alive.current) {if (state.current.phase !== 'speaking') rest(); setSettled(n => n + 1); void refresh()}
      }
    }
  }
  async function audio(blob: Blob) {
    if (!state.current.active || document.hidden) return
    await perform(async abort => {
      move('transcribing')
      const expected = await captured.current
      if (!expected || abort.signal.aborted) return
      if (expected.error) throw expected.error
      const text = await transcribe(blob, abort.signal)
      await heard(text, abort, expected)
    })
  }
  async function heard(text: string, abort: AbortController, expected: {context: VoiceContext; pending: string}) {
    if (abort.signal.aborted || !text.trim()) return
    const standing = standbyMode.current, command = standing ? wakeCommand(text, state.current.data?.wake_word) : text
    if (command === null && !called.current) {
      setHeardText(text.trim()); setNotice(say('호출어 대기 · 들린 말: {text}', {text: text.trim()}))
      return
    }
    setNotice(''); setHeardText('')
    if (standing) {
      called.current = command === ''
      if (called.current) { await speak(say('네, 말씀하세요.')); return }
      text = command ?? text
    }
    const control = voiceControl(text)
    if (standing && control === 'on') { setStandbyMode(false); await speak(say('네, 말씀하세요.')); return }
    if (control === 'on') {
      await speak(say('이미 음성 모드가 켜져 있습니다.'))
    } else if (control === 'off') {
      await speak(say('음성 모드를 멈춥니다.'))
      if (!abort.signal.aborted) pause()
    } else if (control === 'standby') {
      setStandbyMode(true)
      await speak(say('호출어 대기로 전환합니다.'))
    } else await turn(text, abort, expected)
  }
  async function addHeardWakeWord() {
    if (addingWake || !heardText) return
    setAddingWake(true)
    try {
      const settings = await request<{voice?: {wake_word?: string}}>('/api/settings/console')
      const phrase = heardText.replace(/^[\s\p{P}]+|[\s\p{P}]+$/gu, '').replace(/,/g, ' ').replace(/\s+/g, ' ').trim()
      if (!phrase) return
      const phrases = (settings.voice?.wake_word?.trim() || state.current.data?.wake_word || say('테오라')).split(',').map(p => p.trim()).filter(Boolean)
      if (!phrases.some(p => p.toLowerCase() === phrase.toLowerCase())) phrases.push(phrase)
      await request('/api/settings/console', {voice: {wake_word: phrases.join(', ')}}, undefined, 'PUT')
      await refresh()
      setHeardText(''); setNotice('')
    } catch (e) {setError(errorText(e))}
    finally {setAddingWake(false)}
  }
  const startStandby = () => start(true)
  function standby() { if (state.current.active) { setStandbyMode(true); if (!operation.current && state.current.phase !== 'speaking') rest() } }
  async function toggle() {
    speech.current.unlock()
    if (state.current.active) {pause(); return 'stopped'}
    const serial = ++toggleVersion.current
    try {
      const value = await readSettings()
      if (!alive.current || serial !== toggleVersion.current) return
      state.current.data = value; setData(value)
      if (!value.configured) return 'setup'
      await start()
      return state.current.active ? 'started' : 'failed'
    } catch (e) {setError(errorText(e)); return 'failed'}
  }
  useEffect(() => {if (data?.speak_reply === false) {speech.current.cancel(); if (state.current.phase === 'speaking') rest()}}, [data?.speak_reply])
  const callbacks = useRef({refresh, speak, wake, pause, rest})
  callbacks.current = {refresh, speak, wake, pause, rest}
  useEffect(() => {
    alive.current = true
    const visibility = () => {
      if (!state.current.active) return
      const away = say('화면이나 탭이 가려져 듣기를 멈췄습니다. 돌아오면 다시 듣습니다.')
      if (document.hidden) {
        mic.current?.hold(true); speech.current.cancel()
        setHeardText(''); setNotice(away)
      } else {pass(away); void callbacks.current.wake(); if (!operation.current) callbacks.current.rest()}
    }
    document.addEventListener('visibilitychange', visibility)
    return () => {
      alive.current = false; state.current.active = false
      document.removeEventListener('visibilitychange', visibility)
      operation.current?.abort(); captureRead.current?.abort(); mic.current?.close(); speech.current.close(); clearTimeout(callLimit.current)
      void waking.current?.release().catch(() => {})
    }
  }, [])
  useEffect(() => {void refresh()}, [context.settingsVersion])
  useEffect(() => {
    if (!active || !context.conversation) return
    const abort = new AbortController(), id = context.conversation
    void request<View>('/api/conversations/' + encodeURIComponent(id) + '?refresh=1', undefined, abort.signal).then(view => {
      if (abort.signal.aborted || !state.current.active || current.current.conversation !== id) return
      const latest = latestReply(view), seen = seenReply.current.get(id)
      if (seen === undefined) {seenReply.current.set(id, latest); return}
      if (view.status !== 'idle' || operation.current || latest <= seen) return
      const answer = view.items.findLast(it => it.kind === 'assistant')?.text ?? ''
      seenReply.current.set(id, latest)
      if (!answer || state.current.data?.speak_reply === false) return
      const spoken = spokenSummary(answer)
      setNotice(spoken); void speak(spoken).then(() => over(spoken))
    }).catch(e => {if (!abort.signal.aborted) setError(errorText(e))})
    return () => abort.abort()
  }, [active, context.conversation, context.version, settled])
  const resting = phase === 'standby' || phase === 'listening'
  useEffect(() => {
    for (const [id, item] of Object.entries(context.attention)) {
      const key = [id,item.ask,item.since].join(':')
      if (item.state !== 'wait' || announce.current.has(key)) continue
      const tells = state.current.active && data?.announce_alert && id !== context.conversation
      if (tells && state.current.phase !== 'standby' && state.current.phase !== 'listening') continue // told once that is over
      announce.current.add(key)
      if (announce.current.size > 256) announce.current.delete(announce.current.values().next().value!)
      if (tells) void speak(say('{id}에 새로 확인할 일이 있습니다.', {id}))
    }
  }, [context.attention, resting])
  return {data, preview, heardText, addingWake, addHeardWakeWord, phase, active, error, notice, waiting, start, startStandby, standby, toggle, pause, stopSpeech, speak}
}

async function readSettings(): Promise<VoiceSettings> {
  const [{voice = {}}, engine, speaker] = await Promise.all([request<{voice?: import('./preferences').VoiceSettings}>('/api/settings/console'), request<{mode: string}>('/api/voice/engine'), request<Speaker>('/api/voice/speaker')])
  return {own:speaker.installed && speaker.voice !== deviceVoice,configured:engine.mode === 'managed' || engine.mode === 'custom' && !!voice.url?.trim(),wake_word:voice.wake_word || say('테오라'),silence_ms:voice.silence_ms || 1400,speak_reply:voice.speak_reply !== false,announce_alert:voice.announce_alert === true}
}
function latestReply(view: View) {return Math.max(0,...view.items.filter(it => it.kind === 'assistant').map(it => it.id))}

