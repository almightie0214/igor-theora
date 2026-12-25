import { useEffect, useRef, useState } from 'react'
import { accountName, errorText, request, type Account, type ConsoleLogin } from './api'
import { send, useDesktop } from './Desktop'
import { SettingsDialog } from './SettingsControls'
import { say } from './text'

export function balanceConnection(logins: ConsoleLogin[], account?: Account) {
  if (account?.provider !== 'anthropic' || !account.organization_id) return
  for (const login of logins) {
    const organization = login.organizations.find(o => o.uuid === account.organization_id)
    if (organization) return {login,organization}
  }
}

type Props = {account?:Account; logins:ConsoleLogin[]; close:()=>void; refresh:()=>void; registered:()=>void}

export function BalanceDialog({account, logins, close, refresh, registered}: Props) {
  const app = useDesktop()
  const field = useRef<HTMLInputElement>(null)
  const [busy,setBusy] = useState(false)
  const [waiting,setWaiting] = useState(false)
  const [failure,setFailure] = useState('')
  const current = balanceConnection(logins,account)?.login
  const others = logins.filter(l => l !== current)
  const [renew,setRenew] = useState(false)
  const manual = !app && (!current || renew)
  async function register(value:string) {
    setBusy(true); setFailure('')
    try {
      await request('/api/accounts/console',{session_key:value})
      close(); registered()
    } catch (e) {setFailure(errorText(e))}
    finally {setBusy(false)}
  }
  useEffect(() => {
    if (!waiting) return
    const receive = (event:Event) => {
      const reply = (event as CustomEvent<{session_key?:string; error?:string}>).detail
      setWaiting(false)
      if (reply.session_key) void register(reply.session_key)
      else setFailure(reply.error || say('Claude Console에 연결하지 못했습니다'))
    }
    window.addEventListener('theora-anthropic-console', receive, {once:true})
    send('anthropic-console')
    return () => window.removeEventListener('theora-anthropic-console', receive)
  },[waiting])
  function connect() {
    if (app) {
      setFailure(''); setWaiting(true)
    } else if (!manual) setRenew(true)
    else if (field.current) {
      const value = field.current.value.trim()
      if (!value) {setFailure(say('로그인 쿠키 값을 입력하세요')); field.current.focus(); return}
      field.current.value = ''
      void register(value)
    }
  }
  async function remove(id:string) {
    setBusy(true); setFailure('')
    try {
      await request('/api/accounts/console/'+encodeURIComponent(id),undefined,undefined,'DELETE')
      close(); refresh()
    } catch (e) {setFailure(errorText(e))}
    finally {setBusy(false)}
  }
  const locked = busy || waiting
  function connection(login:ConsoleLogin) {
    const names = login.organizations.map(o => o.name || o.uuid).join(', ')
    return <div className="s-row" key={login.id}><small><span className="priv">{names}</span></small>
      <button className="s-text danger s-end" aria-label={say('{names} 잔액 연결 해제', {names})} disabled={locked} onClick={() => void remove(login.id)}>{say('연결 해제')}</button></div>
  }
  return <SettingsDialog title={account ? say('{name} 잔액 조회', {name: accountName(account)}) : say('잔액 연결 관리')} close={() => {if (!locked) close()}} footer={<>
    <button className="s-text" onClick={close} disabled={locked}>{say('닫기')}</button>
    {account && <button className="s-text primary" disabled={locked} onClick={connect}>{waiting ? say('로그인 창에서 진행 중…') : current && !manual ? say('다시 연결') : say('연결')}</button>}
  </>}>
    {account && <p className="s-note">{say('API 키만으로는 잔액을 조회할 수 없습니다. Theora는 Claude Console 로그인을 저장해 같은 조직의 API 키 잔액을 조회합니다.')}</p>}
    {current && connection(current)}
    {manual && account && <label className="s-field">{say('Claude Console 로그인 쿠키')}
      <input ref={field} type="password" autoComplete="off" disabled={busy}/>
      <small>{say('Claude Console에 로그인한 뒤 브라우저 개발자 도구에서 sessionKey 쿠키 값을 복사해 붙여 넣으세요. 다른 사람에게 공유하지 마세요.')}</small></label>}
    {!!others.length && (account ? <details><summary>{say('다른 잔액 연결 관리')}</summary>{others.map(connection)}</details> : others.map(connection))}
    {failure && <p className="banner err" role="alert">{failure}</p>}
  </SettingsDialog>
}
