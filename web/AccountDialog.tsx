import { useEffect, useRef, useState } from 'react'
import { errorText, request, type AccountLogin, type AccountProvider } from './api'
import { SubscriptionLogin } from './SubscriptionLogin'
import { SettingsDialog } from './SettingsControls'

export type AddStep = {page:'providers'; provider?:never} | {page:'key'|'service'|'cli'|'subscription'|'browser'|'device'; provider:string}
export const codexNotice = 'codex는 ChatGPT 구독에 OAuth로 직접 연결하는 비공식 방식입니다. Theora가 로그인 토큰을 저장하고 갱신합니다. codex-cli는 공식 Codex CLI를, openai는 공식 API 키를 사용합니다.'

type Props = {initial:AddStep; login?:AccountLogin; version:number; refresh:()=>void; providers:AccountProvider[]; close:()=>void; registered:()=>void}

export function AccountDialog({initial,providers,close,registered,login,version,refresh}:Props) {
  const [step,setStep] = useState(initial)
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const secret = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null)
  // The key or JSON field takes focus when its page shows. This runs after the dialog has opened and noted its opener;
  // autoFocus would focus the field first and leave the field as the opener focus returns to.
  useEffect(() => { secret.current?.focus() }, [step.page])
  const p = providers.find(p => p.id === step.provider)
  function choose(next:AddStep) {setError(''); setStep(next)}
  async function save() {
    const field = secret.current
    if (p && step.page==='cli') {
      setBusy(true); setError('')
      try {await request('/api/accounts',{provider:p.id}); registered()}
      catch(e) {setError(errorText(e))} finally {setBusy(false)}
      return
    }
    if (!field || !p) return
    if (!field.value.trim() && !p.optional_key) {setError(step.page === 'service' ? '서비스 계정 JSON을 입력하세요' : 'API 키를 입력하세요'); field.focus(); return}
    let credential: {key:string} | {service_account:unknown}
    if (step.page === 'service') {
      try {credential = {service_account:JSON.parse(field.value)}}
      catch {setError('서비스 계정 JSON을 확인하세요'); return}
    } else credential = {key:field.value.trim()}
    field.value = ''
    setBusy(true); setError('')
    try {
      await request('/api/accounts',{provider:p.id,...credential})
      registered()
    } catch (e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  function dismiss() {if (!busy) close()}
  if (step.page === 'browser' || step.page === 'device') return <SubscriptionLogin id={step.provider} provider={p}
    device={step.page === 'device'} existing={login} version={version} close={close} refresh={refresh}/>
  const title = step.page === 'providers' ? '계정 추가' : (p?.name || step.provider)+' '+(step.page === 'subscription' ? '구독 로그인' : step.page === 'cli' ? 'CLI 로그인' : step.page === 'service' ? '서비스 계정' : 'API 키')
  const secretPage = step.page === 'key' || step.page === 'service'
  return <SettingsDialog title={title} close={dismiss} footer={<>
    {(secretPage || step.page === 'subscription') && <button className="s-text" disabled={busy} onClick={() => choose({page:'providers'})}>뒤로</button>}
    <button className="s-text" onClick={dismiss} disabled={busy}>취소</button>
    {step.page === 'cli' && <button className="s-text primary" onClick={save} disabled={busy}>{busy ? '로그인 중…' : '공식 CLI 로그인'}</button>}
    {secretPage && <button className="s-text primary" onClick={save} disabled={busy}>저장</button>}
  </>}>
    {step.page === 'providers' && providers.filter(item => !item.id.startsWith('acp:')).map(item =>
      <div className="provider-choice" key={item.id}><div className="s-row"><b>{item.name}</b>{item.judge_only && <small>판정 전용</small>}<div className="s-end">
        {item.id === 'codex' && <button className="s-text" aria-label="ChatGPT 구독 로그인" onClick={() => choose({page:'subscription',provider:item.id})}>구독 로그인</button>}
        {item.transport==='cli' && <button className="s-text" aria-label={item.name+' CLI 로그인'} onClick={() => choose({page:'cli',provider:item.id})}>CLI 로그인</button>}
        {item.key && <button className="s-text" aria-label={item.name+' API 키'} onClick={() => choose({page:'key',provider:item.id})}>API 키</button>}
        {item.service_account && <button className="s-text" aria-label={item.name+' 서비스 계정'} onClick={() => choose({page:'service',provider:item.id})}>서비스 계정</button>}
      </div></div></div>)}
    {step.page === 'subscription' && <>
      <p className="s-note">{codexNotice}</p>
      <div className="s-row">
        <button className="s-text primary" onClick={() => choose({page:'browser',provider:step.provider})}>브라우저 로그인</button>
        <button className="s-text" onClick={() => choose({page:'device',provider:step.provider})}>기기 코드 로그인</button>
      </div>
    </>}
    {step.page === 'cli' && <p className="s-note">설치한 공식 명령으로 이 컴퓨터에서 로그인합니다. 브라우저가 열리지 않으면 터미널에서 theora login {p?.id} 명령을 실행하세요. {p?.multi_account ? '로그인마다 별도 계정을 추가합니다. 계정 순서대로 시도합니다.' : '단일 계정만 지원합니다.'}</p>}
    {p?.optional_key && <p className="s-note">인증이 필요 없는 서버는 API 키를 비워 두고 저장하세요.</p>}
    {step.page === 'service' && <label className="s-field">서비스 계정 JSON<textarea ref={node => {secret.current=node}} spellCheck={false} autoComplete="off"/></label>}
    {step.page === 'key' && <label className="s-field">API 키<input type="password" ref={node => {secret.current=node}} autoComplete="off"/></label>}
    {error && <p className="banner err" role="alert">{error}</p>}
  </SettingsDialog>
}
