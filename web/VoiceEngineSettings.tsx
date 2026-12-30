import { useEffect, useRef, useState } from 'react'
import { errorText, request } from './api'
import { ConfirmAction } from './Modal'
import { language, say } from './text'
import type { VoiceSettings } from './preferences'
import type { VoiceEngine } from './voiceEngine'

export function VoiceEngineSettings({settings, managed}: {settings?: VoiceSettings; managed: () => void}) {
  const [engine,setEngine] = useState<VoiceEngine>(), [model,setModel] = useState(''), [busy,setBusy] = useState(false), [error,setError] = useState(''), [remove,setRemove] = useState(false)
  const selected = useRef(false)
  useEffect(() => {
    let alive = true, timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {const next = await request<VoiceEngine>('/api/voice/engine'); if (alive) {setEngine(next); if (!selected.current) setModel(next.installed && !next.language_mismatch ? next.model : next.recommended_model); if (next.installing) timer = setTimeout(() => void refresh(),500)}}
      catch(e) {if(alive) setError(errorText(e))}
    }
    void refresh()
    return () => {alive=false;clearTimeout(timer)}
  }, [settings,busy])
  async function run(action: string, body = {}) {
    setBusy(true);setError('')
    try {await request(action === 'test' ? '/api/voice/test' : '/api/voice/engine' + (action === 'delete' ? '' : '/' + action), body, undefined, action === 'delete' ? 'DELETE' : 'POST')}
    catch(e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  const locked = busy || engine?.installing
  return <div className="voice-engine">
    <h3>{say('로컬 음성 엔진 (이 PC에서 무료)')}</h3>
    {engine && <>
      <p>{engine.has_cuda ? say('NVIDIA 그래픽 카드 사용: {name}',{name:engine.gpu_name}) : say('CPU로 실행')} · {say('현재 음성 언어: {language}',{language:languageName(engine.effective_language)})}</p>
      {!engine.supported && <p role="alert">{say('이 운영체제에서는 외부 음성 서버를 연결하세요.')}</p>}
      <label>{say('음성 인식 모델')}<select value={model} disabled={locked} onChange={e=>{selected.current=true;setModel(e.target.value)}}>
        {engine.models.map(item=><option key={item.id} value={item.id}>{modelName(item.id)} · {item.size_mb >= 1000 ? say('약 {size} GB',{size:(item.size_mb/1000).toFixed(1)}) : say('약 {size} MB',{size:item.size_mb})}{item.id===engine.recommended_model ? ' · '+say('추천') : ''}{item.english_only ? ' · '+say('영어 전용') : ''}</option>)}
      </select></label>
      {engine.language_mismatch && <div role="alert" className="voice-engine-warning">{say('영어 전용 모델은 현재 언어를 인식할 수 없습니다. 다국어 모델로 바꾸세요.')} <button className="btn primary" disabled={locked} onClick={()=>void run('install',{model:engine.recommended_model})}>{say('다국어 모델로 바꾸기')}</button></div>}
      {engine.installing ? <div role="status"><p>{say('음성 엔진 설치 중')} · {installStage(engine.stage)}</p><progress max={engine.total_bytes || undefined} value={engine.total_bytes ? engine.downloaded_bytes : undefined}/><small>{Math.round(engine.downloaded_bytes/1e6)} / {Math.round(engine.total_bytes/1e6)} MB</small> <button className="btn" disabled={busy} onClick={()=>void run('cancel')}>{say('취소')}</button></div> : <div className="voice-engine-actions">
        {!engine.installed ? <button className="btn primary" disabled={busy || !engine.supported} onClick={()=>void run('install',{model})}>{say('자동 설치')}</button> : <>
          <p role="status">{engine.running ? say('실행 중') : say('설치됨 · 음성 시작 시 자동 실행')} · {engine.model} · {Math.round(engine.disk_bytes/1e6)} MB</p>
          <button className="btn" disabled={busy || engine.starting} onClick={()=>void run(engine.running?'stop':'start')}>{engine.running?say('중지'):say('시작')}</button>
          {engine.mode==='managed' && <button className="btn" disabled={busy} onClick={()=>void run('test')}>{say('연결 시험')}</button>}
          {model!==engine.model && <button className="btn primary" disabled={busy} onClick={()=>void run('install',{model})}>{say('모델 변경')}</button>}
          {engine.mode!=='managed' && <button className="btn" disabled={busy} onClick={managed}>{say('로컬 음성 엔진 사용')}</button>}
          <button className="btn" disabled={busy} onClick={()=>setRemove(true)}>{say('설치 삭제')}</button>
        </>}
      </div>}
      {(error || engine.error || engine.last_error) && <p role="alert">{error || engine.error || engine.last_error}</p>}
    </>}
    {!engine && error && <p role="alert">{error}</p>}
    {remove && <ConfirmAction title={say('설치 삭제')} description={say('내려받은 음성 엔진과 모델을 이 PC에서 삭제합니다.')} action="delete" label={say('설치 삭제')} close={()=>setRemove(false)} confirm={()=>void run('delete')}/>}
  </div>
}

function languageName(code: string) {
  if (code === 'auto') return say('자동 감지')
  try {return new Intl.DisplayNames([language],{type:'language'}).of(code) || code} catch {return code}
}
function modelName(id: string) {
  const names: Record<string,string> = {'base.en':say('빠른 영어 인식'), 'small.en':say('정확한 영어 인식'), 'large-v3-turbo-q5_0':say('다국어 인식 · 적은 메모리'), 'large-v3-turbo':say('다국어 인식 · 높은 정확도')}
  return (names[id] || id) + ' (' + id + ')'
}
function installStage(stage: string) {
  const stages: Record<string,string> = {binary:say('엔진 내려받는 중'),engine:say('엔진 내려받는 중'),vad:say('음성 감지 모델 내려받는 중'),model:say('음성 인식 모델 내려받는 중'),extract:say('설치 파일 푸는 중')}
  return stages[stage] || say('설치 준비 중')
}
