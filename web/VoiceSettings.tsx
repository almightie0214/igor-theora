import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { usePreferences, type VoiceSettings as Settings } from './preferences'
import { say } from './text'
import { VoiceEngineSettings } from './VoiceEngineSettings'

export function VoiceSettings() {
  const {voice, save, error} = usePreferences()
  const [draft, setDraft] = useState<Settings>(voice ?? {}), [busy, setBusy] = useState(false), [result, setResult] = useState('')
  useEffect(() => setDraft(voice ?? {}), [voice])
  const change = (next: Partial<Settings>) => setDraft(d => ({...d, ...next}))
  async function test() {
    setBusy(true); setResult('')
    try {await request('/api/voice/test', {url:draft.url ?? '',model:draft.model ?? '',language:draft.language ?? ''});setResult(say('연결되었습니다'))}
    catch(e) {setResult(errorText(e))}
    finally {setBusy(false)}
  }
  return <section className="s-group" data-setting="voice" id="voice">
    <div className="s-head"><h2>{say('음성 서버')}</h2></div>
    <VoiceEngineSettings settings={voice} managed={()=>void save({voice:{...draft,source:'managed'}})}/>
    <form onSubmit={e=>{e.preventDefault();void save({voice:draft})}}>
      <div className="s-field"><label>{say('음성 인식 언어 코드')}<input list="voice-languages" value={draft.language ?? ''} placeholder={say('화면 언어 따라가기')} maxLength={16} onChange={e=>change({language:e.target.value})}/></label>
        <datalist id="voice-languages"><option value="ko">{say('한국어')}</option><option value="en">English</option><option value="ja">日本語</option><option value="zh">中文</option><option value="auto">{say('자동 감지')}</option></datalist></div>
      <div className="s-field"><label>{say('무음 대기 시간 (밀리초)')}<input type="number" min={500} max={5000} step={100} value={draft.silence_ms || 1400} onChange={e=>change({silence_ms:Number(e.target.value)})}/></label></div>
      <div className="s-field"><label>{say('호출어')}<input value={draft.wake_word ?? ''} placeholder={say('테오라')} onChange={e=>change({wake_word:e.target.value})}/></label><small>{say('비워 두면 테오라, 여러 호출어는 쉼표로 구분하세요.')} {say('익숙한 한국어 단어를 호출어로 쓰거나 Silero VAD를 켜면 인식에 도움이 됩니다.')}</small></div>
      <label><input type="checkbox" checked={draft.speak_reply ?? true} onChange={e=>change({speak_reply:e.target.checked})}/>{say('음성으로 답 읽어 주기')}</label>
      <label><input type="checkbox" checked={draft.announce_alert ?? false} onChange={e=>change({announce_alert:e.target.checked})}/>{say('새 확인 요청을 음성으로 알리기')}</label>
      <div className="s-field"><button className="btn primary" type="submit">{say('저장')}</button></div>
    </form>
    <details className="voice-advanced" open={voice?.source==='custom' || !voice?.source && !!voice?.url}>
      <summary>{say('고급 설정 (외부 음성 서버 직접 연결)')}</summary>
      <p>{say('OpenAI 호환 /v1/audio/transcriptions 서버도 사용할 수 있습니다. HTTP 주소는 이 PC만 허용하며 원격 서버는 HTTPS가 필요합니다.')}</p>
      <form onSubmit={e=>{e.preventDefault();void save({voice:{...draft,source:'custom'}})}}>
        <div className="s-field"><label>{say('음성 서버 주소')}<input type="url" value={draft.url ?? ''} placeholder="http://127.0.0.1:8080" onChange={e=>change({url:e.target.value})}/></label></div>
        <div className="s-field"><label>{say('음성 인식 모델')}<input value={draft.model ?? ''} placeholder="whisper-1" onChange={e=>change({model:e.target.value})}/></label></div>
        <div className="s-field"><button className="btn" type="submit">{say('저장')}</button> <button className="btn" type="button" disabled={busy} onClick={()=>void test()}>{say('연결 시험')}</button></div>
      </form>
    </details>
    {result && <p role="status">{result}</p>}{error && <p role="alert">{error}</p>}
  </section>
}
