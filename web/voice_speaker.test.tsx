import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, select, sendEvent } from './console_fixture'
import type { View } from './conversation'
import type { Speaker } from './speaker'

const ready: Speaker = {supported:true,installed:true,installing:false,voice:'F1',voices:['F1','F2','M1'],size_bytes:154e6,disk_bytes:169e6,stage:'',downloaded_bytes:0,total_bytes:0,error:'',last_error:''}

/** The sound of the browser: what this PC made, and what the device says itself. */
function ears() {
  const played: {text: string; end: () => void; stop: ReturnType<typeof vi.fn>}[] = [], said: {text: string; lang?: string; onend?: () => void; onerror?: (event: {error: string}) => void}[] = []
  const track = {stop: vi.fn(), enabled: true, addEventListener: vi.fn()}, stream = {getTracks: () => [track], getAudioTracks: () => [track]}
  vi.stubGlobal('navigator', new Proxy(navigator, {get: (target, key) => key === 'mediaDevices' ? {getUserMedia: async () => stream} : Reflect.get(target, key)}))
  vi.stubGlobal('AudioContext', class {
    state = 'running'; destination = {}
    resume() {return Promise.resolve()}
    close() {return Promise.resolve()}
    createMediaStreamSource() {return {connect() {}}}
    createAnalyser() {return {fftSize: 2048, getFloatTimeDomainData: (samples: Float32Array) => samples.fill(0)}}
    async decodeAudioData(data: ArrayBuffer) {return {duration: 60, text: new TextDecoder().decode(data)}}
    createBufferSource() {
      const source = {buffer: undefined as {text: string} | undefined, onended: undefined as (() => void) | null | undefined, connect() {}, stop: vi.fn(),
        start() {played.push({text: source.buffer!.text, end: () => source.onended?.(), stop: source.stop})}}
      return source
    }
  })
  vi.stubGlobal('SpeechSynthesisUtterance', class {constructor(public text: string) {}})
  vi.stubGlobal('speechSynthesis', {cancel() {}, speak: (utterance: {text: string}) => {if (utterance.text.trim()) said.push(utterance)}})
  return {played, said}
}
/** This PC makes a sound that holds the words, and tells what it was asked for. */
function speaks(answer: (text: string) => Response = text => new Response(text)) {
  const asked: {text: string; voice?: string}[] = []
  reply('/api/voice/speak', (r: RequestInit) => {
    const body = JSON.parse(String(r.body))
    asked.push(body)
    return answer(body.text)
  })
  return asked
}
/** Voice mode in a conversation whose next answer is given to it. */
async function listening() {
  const settings = {...await (await fetch('/api/settings/console', {})).json(), voice: {url: 'http://127.0.0.1:8080'}}
  reply('/api/settings/console', () => Response.json(settings))
  reply('/api/voice/engine', {mode:'custom',models:[],supported:true})
  reply('/api/voice/speaker', ready)
  const warmed = vi.fn()
  reply('/api/voice/speaker/start', () => {warmed(); return Response.json(ready)})
  const path = conversation()
  let view: View = await (await fetch('/api/conversations/spring', {})).json(), reads = 0
  reply('/api/conversations/spring', () => {reads++; return Response.json(view)})
  await open(path)
  const before = reads
  window.dispatchEvent(new Event('theora-voice-toggle'))
  await element('.voice-bar .voice-status', '듣는 중')
  await vi.waitFor(() => expect(reads).toBeGreaterThan(before))
  expect(warmed).toHaveBeenCalledOnce()
  let id = 100
  return (text: string) => {
    view = {...view, items: [...view.items, {id: ++id, kind: 'assistant', text, recorded_at: new Date().toISOString()}]}
    sendEvent('status', {conversation: 'spring'})
  }
}

it('목소리를 내려받아 고르고 들어 본 뒤 기기 음성으로 바꾸면 지울 수 있다', async () => {
  const {played} = ears(), asked = speaks()
  let speaker: Speaker = {...ready, installed: false, disk_bytes: 0}
  const settings = await (await fetch('/api/settings/console', {})).json()
  reply('/api/settings/console', (r: RequestInit) => {
    if (r.method === 'PUT') {settings.voice = JSON.parse(String(r.body)).voice; speaker = {...speaker, voice: settings.voice.speaker}}
    return Response.json(settings)
  })
  reply('/api/voice/speaker', (r: RequestInit) => {
    if (r.method === 'DELETE') speaker = {...speaker, installed: false, disk_bytes: 0}
    return Response.json(speaker)
  })
  reply('/api/voice/speaker/install', () => {speaker = {...speaker, installing: true, downloaded_bytes: 45e6, total_bytes: 154e6}; return Response.json(speaker)})
  await open('/settings/alerts')
  await element('[data-setting="speaker"]', '지금은 기기 음성으로 읽습니다 · 약 154 MB')
  ;(await button('내려받기')).click()
  await element('[data-setting="speaker"]', '목소리 내려받는 중 · 45 / 154 MB')
  speaker = {...ready}
  const choice = await element('[data-setting="speaker"] select') as HTMLSelectElement
  expect(choice.value).toBe('F1')
  select(choice, 'M1')
  await vi.waitFor(() => expect(settings.voice.speaker).toBe('M1'))
  await vi.waitFor(() => expect((document.querySelector('[data-setting="speaker"] select') as HTMLSelectElement).value).toBe('M1'))
  ;(await button('들어 보기')).click()
  await vi.waitFor(() => expect(played).toHaveLength(1))
  expect(asked[0]).toMatchObject({voice: 'M1', text: '안녕하세요.'})
  ;(await button('멈추기')).click()
  await button('들어 보기')
  expect(played[0].stop).toHaveBeenCalled()
  expect(document.querySelector('[data-setting="speaker"] .danger')).toBeNull()
  select(document.querySelector('[data-setting="speaker"] select') as HTMLSelectElement, 'device')
  ;(await element('[data-setting="speaker"] .danger', '지우기')).click()
  ;(await element('[role="dialog"] .danger, [role="alertdialog"] .danger', '지우기')).click()
  await button('내려받기')
})

it('답을 문장 순서대로 이 PC의 목소리로 읽고, 한 문장을 읽는 동안 다음 문장만 미리 만든다', async () => {
  const {played, said} = ears(), asked = speaks(), answer = await listening()
  answer('## 결과\n- v0.6.5를 올렸습니다.\n- 시험 132개 통과\n\n모두 끝났습니다. 확인해 주세요.')
  await vi.waitFor(() => expect(played).toHaveLength(1))
  expect(played[0].text).toBe('결과.')
  // The point in a number ends no sentence, and a line of a list does.
  for (const [i, text] of ['v0.6.5를 올렸습니다.', '시험 132개 통과.', '모두 끝났습니다.'].entries()) {
    await vi.waitFor(() => expect(asked).toHaveLength(i + 2))
    await new Promise(resolve => setTimeout(resolve, 20))
    expect(asked).toHaveLength(i + 2)
    played[i].end()
    await vi.waitFor(() => expect(played[i + 1]?.text).toBe(text))
  }
  await element('.voice-bar .voice-status', '말하는 중')
  ;(await element('.voice-bar [role="button"]')).click()
  await element('.voice-bar .voice-status', '듣는 중')
  expect(played[3].stop).toHaveBeenCalled()
  await new Promise(resolve => setTimeout(resolve, 20))
  expect(played).toHaveLength(4)
  expect(said).toHaveLength(0)
})

it('모르는 언어의 문장만 기기 음성으로 읽고, 소리를 만들지 못하면 기기 음성으로 이어 읽으며 까닭을 보인다', async () => {
  const {played, said} = ears()
  const answer = await listening()
  speaks(text => text.startsWith('测试') ? new Response(null, {status: 204}) : text.startsWith('셋') ? Response.json({error: '소리를 만들지 못했습니다: 메모리가 모자랍니다'}, {status: 502}) : new Response(text))
  answer('하나입니다. 测试通过了。 둘입니다. 셋입니다. 넷입니다.')
  await vi.waitFor(() => expect(played.at(-1)?.text).toBe('하나입니다.'))
  played.at(-1)!.end()
  await vi.waitFor(() => expect(said.at(-1)).toMatchObject({text: '测试通过了。', lang: 'zh-CN'}))
  said.at(-1)!.onend!()
  await vi.waitFor(() => expect(played.at(-1)?.text).toBe('둘입니다.'))
  expect(document.querySelector('.voice-bar [role="alert"]')).toBeNull()
  played.at(-1)!.end()
  await vi.waitFor(() => expect(said.at(-1)?.text).toBe('셋입니다.'))
  await element('.voice-bar [role="alert"]', '기기 음성으로 읽습니다. 소리를 만들지 못했습니다: 메모리가 모자랍니다')
  said.at(-1)!.onend!()
  await vi.waitFor(() => expect(said.at(-1)?.text).toBe('넷입니다.'))
  said.at(-1)!.onend!()
  await element('.voice-bar .voice-status', '듣는 중')
  expect(played).toHaveLength(2)
  // A device without a voice for one sentence reads the others.
  answer('다시 하나입니다. 测试通过了。 다시 둘입니다.')
  await vi.waitFor(() => expect(played.at(-1)?.text).toBe('다시 하나입니다.'))
  played.at(-1)!.end()
  await vi.waitFor(() => expect(said).toHaveLength(4))
  said.at(-1)!.onerror!({error: 'language-unavailable'})
  await vi.waitFor(() => expect(played.at(-1)?.text).toBe('다시 둘입니다.'))
  played.at(-1)!.end()
  await element('.voice-bar [role="alert"]', '소리 내어 읽지 못했습니다: language-unavailable')
})
