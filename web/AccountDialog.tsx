import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { dismissAccountLogin, errorText, request, type AccountLogin, type AccountProvider } from './api'
import { SubscriptionLogin } from './SubscriptionLogin'
import { SettingsDialog } from './SettingsControls'

export type AddStep = {page:'providers'; provider?:string} | {page:'key'|'service'|'login'; provider:string}
type Props = {initial:AddStep; providers:AccountProvider[]; login?:AccountLogin; version:number; close:()=>void; refresh:()=>void; registered:()=>void}

export function AccountDialog({initial,providers,login,version,close,refresh,registered}:Props) {
  const [step,setStep] = useState(initial)
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const secret = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null)
  const shownFailure = useRef<string>(undefined)
  useLayoutEffect(() => {
    if (!login?.error || step.page === 'login') shownFailure.current = undefined
    else if (step.page === 'providers' && (!step.provider || step.provider === login.provider)) shownFailure.current = login.provider
  },[step,login])
  useEffect(() => () => {
    if (shownFailure.current) void dismissAccountLogin(shownFailure.current).then(refresh,refresh)
  },[])
  // The key or JSON field takes focus when its page shows. This runs after the dialog has opened and noted its opener;
  // autoFocus would focus the field first and leave the field as the opener focus returns to.
  useEffect(() => { secret.current?.focus() }, [step.page])
  const p = providers.find(p => p.id === step.provider)
  function choose(next:AddStep) {setError(''); setStep(next)}
  async function save() {
    const field = secret.current
    if (!field || !p) return
    if (!field.value.trim()) {setError(step.page === 'service' ? '서비스 계정 JSON을 입력하세요' : 'API 키를 입력하세요'); field.focus(); return}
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
  async function dismiss() {
    if (busy) return
    if (shownFailure.current) {
      setBusy(true)
      try {await dismissAccountLogin(shownFailure.current); shownFailure.current = undefined; refresh()}
      catch (e) {setError(errorText(e)); return}
      finally {setBusy(false)}
    }
    close()
  }
  if (step.page === 'login') return <SubscriptionLogin provider={p} id={step.provider} existing={login} version={version} close={close} refresh={refresh}/>
  const title = step.page === 'providers' ? '계정 추가' : (p?.name || step.provider)+' '+(step.page === 'service' ? '서비스 계정' : 'API 키')
  const secretPage = step.page === 'key' || step.page === 'service'
  return <SettingsDialog title={title} close={dismiss} footer={<>
    {secretPage && <button className="s-text" disabled={busy} onClick={() => choose({page:'providers'})}>뒤로</button>}
    <button className="s-text" onClick={dismiss} disabled={busy}>취소</button>
    {secretPage && <button className="s-text primary" onClick={save} disabled={busy}>저장</button>}
  </>}>
    {step.page === 'providers' && providers.filter(item => !step.provider || item.id === step.provider).map(item =>
      <div className="provider-choice" key={item.id}><div className="s-row"><b>{item.name}</b>{item.judge_only && <small>판정 전용</small>}<div className="s-end">
        {item.login && <button className="s-text" aria-label={item.name+' 구독 로그인'} onClick={() => choose({page:'login',provider:item.id})}>구독 로그인</button>}
        {item.key && <button className="s-text" aria-label={item.name+' API 키'} onClick={() => choose({page:'key',provider:item.id})}>API 키</button>}
        {item.service_account && <button className="s-text" aria-label={item.name+' 서비스 계정'} onClick={() => choose({page:'service',provider:item.id})}>서비스 계정</button>}
      </div></div>{login?.provider === item.id && login.error && <p className="banner err" role="alert">{login.error}</p>}</div>)}
    {step.page === 'service' && <label className="s-field">서비스 계정 JSON<textarea ref={node => {secret.current=node}} spellCheck={false} autoComplete="off"/></label>}
    {step.page === 'key' && <label className="s-field">API 키<input type="password" ref={node => {secret.current=node}} autoComplete="off"/></label>}
    {error && <p className="banner err" role="alert">{error}</p>}
  </SettingsDialog>
}
