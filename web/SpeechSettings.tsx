import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { ConfirmAction } from './Modal'
import type { VoiceSettings } from './preferences'
import { ChoiceSetting, FieldSetting, InnerPage, PickSetting, Setting } from './Setting'
import { settingRows } from './settingRows'
import { language, say } from './text'
import type { EngineControl, VoiceEngine } from './voiceEngine'

/** Whether the speech goes to a server the person named and not to the engine of this PC. */
export const ownServer = (voice: VoiceSettings) => voice.source === 'custom' || !voice.source && !!voice.url

/** Where speech becomes words: the engine on this PC, or a server. */
export function SpeechSettings({voice, control, failure, keep, back}: {voice: VoiceSettings; control: EngineControl; /** Why the last choice was not kept. */ failure: string; keep: (change: VoiceSettings) => void; back: () => void}) {
  const server = ownServer(voice)
  return <InnerPage title={settingRows.speech.name} note={say('말을 글로 바꾸는 곳입니다')} back={back}>
    {failure && <p role="alert" className="banner err">{failure}</p>}
    <ChoiceSetting of="speechFrom" value={server ? 'custom' : 'managed'} choices={[['managed', say('이 PC')], ['custom', say('외부 서버')]]} choose={source => keep({source})}
      note={server ? say('OpenAI 호환 /v1/audio/transcriptions 서버에 연결합니다') : say('무료이고 녹음이 PC 밖으로 나가지 않습니다')}/>
    {server ? <Server voice={voice} keep={keep}/> : <Engine {...control}/>}
  </InnerPage>
}

function Server({voice, keep}: {voice: VoiceSettings; keep: (change: VoiceSettings) => void}) {
  const [busy, setBusy] = useState(false), [result, setResult] = useState<{error?: string}>()
  async function test() {
    setBusy(true); setResult(undefined)
    try { await request('/api/voice/test', {url: voice.url ?? '', model: voice.model ?? '', language: voice.language ?? ''}); setResult({}) }
    catch (e) { setResult({error: errorText(e)}) }
    finally { setBusy(false) }
  }
  useEffect(() => setResult(undefined), [voice.url, voice.model])
  return <>
    <FieldSetting of="speechUrl" under value={voice.url ?? ''} placeholder="http://127.0.0.1:8080" note={say('이 PC가 아니면 HTTPS 주소만 됩니다')} keep={url => keep({url})}/>
    <FieldSetting of="speechModel" under value={voice.model ?? ''} placeholder="whisper-1" keep={model => keep({model})}/>
    <Setting of="speechLink" under note={result && (result.error ? <span role="alert">{result.error}</span> : <span role="status">{say('연결되었습니다')}</span>)}>
      <span className="s-end"><button type="button" className="btn" disabled={busy || !voice.url} onClick={() => void test()}>{say('연결 시험')}</button></span></Setting>
  </>
}

function Engine({engine, model, pick, busy, error, run}: EngineControl) {
  const [remove, setRemove] = useState(false)
  if (!engine) return error ? <p role="alert">{error}</p> : null
  const locked = busy || engine.installing, failure = error || engine.error || engine.last_error
  return <>
    {!engine.supported && <p role="alert">{say('이 운영체제에서는 외부 음성 서버를 연결하세요.')}</p>}
    <PickSetting of="speechModel" under value={model} disabled={locked} choices={engine.models.map(m => [m.id, modelLine(m, engine)] as const)} choose={pick}
      note={engine.language_mismatch && <span role="alert">{say('영어 전용 모델은 현재 언어를 인식할 수 없습니다. 다국어 모델로 바꾸세요.')}</span>}/>
    <Setting of="engine" under note={failure ? <span role="alert">{failure}</span> : engineState(engine)}>
      <span className="s-end">{engine.installing ? <><progress aria-label={say('음성 엔진 설치 중')} max={engine.total_bytes || undefined} value={engine.total_bytes ? engine.downloaded_bytes : undefined}/>
        <button type="button" className="btn" disabled={busy} onClick={() => void run('cancel')}>{say('취소')}</button></>
        : engine.language_mismatch ? <button type="button" className="btn primary" disabled={locked} onClick={() => void run('install', {model: engine.recommended_model})}>{say('다국어 모델로 바꾸기')}</button>
        : !engine.installed ? <button type="button" className="btn primary" disabled={busy || !engine.supported} onClick={() => void run('install', {model})}>{say('자동 설치')}</button>
        : model !== engine.model ? <button type="button" className="btn primary" disabled={busy} onClick={() => void run('install', {model})}>{say('모델 변경')}</button>
        : <><button type="button" className="btn" disabled={busy || engine.starting} onClick={() => void run(engine.running ? 'stop' : 'start')}>{engine.running ? say('중지') : say('시작')}</button>
          <button type="button" className="btn" disabled={busy} onClick={() => void run('test')}>{say('연결 시험')}</button></>}
        {engine.installed && !engine.installing && <button type="button" className="btn danger" disabled={busy} onClick={() => setRemove(true)}>{say('설치 삭제')}</button>}</span></Setting>
    {remove && <ConfirmAction title={say('설치 삭제')} description={say('내려받은 음성 엔진과 모델을 이 PC에서 삭제합니다.')} action="delete" label={say('설치 삭제')} close={() => setRemove(false)} confirm={() => void run('delete')}/>}
  </>
}

const megabytes = (bytes: number) => Math.round(bytes / 1e6)
function engineState(engine: VoiceEngine) {
  if (engine.installing) return installStage(engine.stage) + ' · ' + megabytes(engine.downloaded_bytes) + ' / ' + megabytes(engine.total_bytes) + ' MB'
  const on = engine.has_cuda ? say('NVIDIA 그래픽 카드 사용: {name}', {name: engine.gpu_name}) : say('CPU로 실행')
  return [engine.installed ? engine.running ? say('실행 중') : say('설치됨 · 음성 시작 시 자동 실행') : say('아직 설치하지 않았습니다'), engine.installed && megabytes(engine.disk_bytes) + ' MB', on].filter(Boolean).join(' · ')
}
function modelLine({id, size_mb, english_only}: VoiceEngine['models'][number], {recommended_model}: VoiceEngine) {
  return [modelName(id), size_mb >= 1000 ? say('약 {size} GB', {size: (size_mb / 1000).toFixed(1)}) : say('약 {size} MB', {size: size_mb}), id === recommended_model && say('추천'), english_only && say('영어 전용')].filter(Boolean).join(' · ')
}
function modelName(id: string) {
  const names: Record<string, string> = {'base.en': say('빠른 영어 인식'), 'small.en': say('정확한 영어 인식'), 'large-v3-turbo-q5_0': say('다국어 인식 · 적은 메모리'), 'large-v3-turbo': say('다국어 인식 · 높은 정확도')}
  return names[id] || id
}
function installStage(stage: string) {
  const stages: Record<string, string> = {binary: say('엔진 내려받는 중'), engine: say('엔진 내려받는 중'), vad: say('음성 감지 모델 내려받는 중'), model: say('음성 인식 모델 내려받는 중'), extract: say('설치 파일 푸는 중')}
  return stages[stage] || say('설치 준비 중')
}

// What Whisper hears, which the speech servers that speak its language take as well.
const heard = ('ko en ja zh af am ar as az ba be bg bn bo br bs ca cs cy da de el es et eu fa fi fo fr gl gu ha haw he hi hr ht hu hy id is it jw ka kk km kn la lb ln lo lt lv mg mi mk ml mn mr ms mt my ne nl nn no oc pa pl ps pt ro ru sa sd si sk sl sn so sq sr su sv sw ta te tg th tk tl tr tt uk ur uz vi yi yo yue').split(' ')
// Browsers leave the names of some out.
const unnamed: Record<string, string> = {ba: 'Bashkir', bo: 'Tibetan', jw: 'Javanese', lb: 'Luxembourgish', mg: 'Malagasy', sa: 'Sanskrit', sd: 'Sindhi', su: 'Sundanese', tg: 'Tajik', tk: 'Turkmen', tt: 'Tatar', yue: 'Cantonese'}
/** Its name in the language of the screen, or in English where the browser does not know that one. */
function languageName(code: string) {
  try {
    const name = new Intl.DisplayNames([language], {type: 'language', fallback: 'none'}).of(code)
    return name && name !== code ? name : unnamed[code] ?? code
  } catch { return code }
}
/** The languages to speak in. One kept before that is none of these stays among them. */
export const spoken = (kept = ''): [string, string][] => [['', say('화면 언어와 같게')], ['auto', say('자동 감지')],
  ...[...new Set([...heard, ...kept && kept !== 'auto' ? [kept] : []])].map((code): [string, string] => [code, languageName(code)])]
