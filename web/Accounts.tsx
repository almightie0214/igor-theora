import { useEffect, useRef, useState } from 'react'
import { accountName, errorText, request, type Account, type AccountList, type AccountProvider } from './api'
import { AccountDialog, codexNotice, type AddStep } from './AccountDialog'
import { CustomProviders } from './CustomProviders'
import { Icon, IconButton } from './icons'
import { OrderHandle, reordered, SettingsDialog } from './SettingsControls'
import { QuotaBars, useNow } from './Quota'

function rejectionReason(raw:string) {
  try {
    const detail = JSON.parse(raw)
    const message = detail?.error?.message ?? detail?.message ?? detail?.error
    if (typeof message === 'string') return message
  } catch { /* The provider returned plain text. */ }
  return raw
}

function AccountUsage({a,now,add}: {a:Account; now:number; add:()=>void}) {
  if (a.provider.startsWith('acp:')) return <div className="account-state">{a.auth_error || a.rejection?.reason || '명령 연결 · 인증과 한도는 에이전트에서 확인'}</div>
  if (a.auth_error) return <div className="account-state auth-error"><i className="dot err"/><span>{a.auth_error}</span></div>
  if (a.rejection) return <div className="account-state"><i className="dot err"/>
    {['거부됨',a.rejection.status,rejectionReason(a.rejection.reason)].filter(Boolean).join(' ')}<button className="s-text" onClick={add}>다시 로그인</button></div>
  if (!a.logged_in) return <div className="account-state">계정 없음<button className="s-text" onClick={add}>추가</button></div>
  return <>{!!a.windows?.length && <QuotaBars windows={a.windows} now={now}/>}
    {a.credits && <div className="account-state">잔액 <b>{a.credits}</b></div>}</>
}

function accountStep(p:AccountProvider):AddStep {
  return {provider:p.id,page:p.id==='codex' ? 'subscription' : p.transport==='cli' ? 'cli' : p.service_account ? 'service' : 'key'}
}

function AccountIdentity({account:a, provider, refresh}: {account:Account; provider:AccountProvider; refresh:()=>void}) {
  const [editing,setEditing] = useState(false)
  const [saving,setSaving] = useState(false)
  const [error,setError] = useState('')
  const [visible,setVisible] = useState(false)
  const label = accountName(a)
  const kind = a.kind === 'subscription' ? 'ChatGPT 구독' : a.kind === 'cli' ? (a.provider.startsWith('acp:') ? '사용자 지정 ACP' : '구독 한도') : a.kind === 'no_key' ? '키 없음' : a.kind === 'service_account' ? '서비스 계정' : 'API 키'
  const info = [kind,provider.judge_only && '판정 전용'].filter(Boolean).join(' · ')
  async function save(value:string) {
    setEditing(false)
    const name = value.trim()
    if ((name || a.account) === label) return
    setSaving(true)
    try {
      await request('/api/accounts/'+encodeURIComponent(a.account)+'/name',{provider:a.provider,name},undefined,'PUT')
      refresh()
    } catch (e) {setError(errorText(e))}
    finally {setSaving(false)}
  }
  const toggle = visible ? '이메일 가리기' : '이메일 보이기'
  return <div className="account-who">
    {editing ? <input className="account-edit" aria-label="계정 이름" autoFocus defaultValue={label} onFocus={e => e.target.select()}
      onBlur={e => void save(e.target.value)}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing) return
        if (e.key === 'Enter') {e.preventDefault(); e.currentTarget.blur()}
        if (e.key === 'Escape') {
          e.preventDefault(); e.stopPropagation()
          e.currentTarget.value = label
          e.currentTarget.blur()
        }
      }}/> : a.account && (a.kind !== 'cli' || provider.multi_account) ? <button className="account-name" title={label+' 이름 바꾸기'} disabled={saving}
        onClick={() => {setError(''); setEditing(true)}}>{label}</button> : <b>{label}</b>}
    {a.logged_in && <small><span>{info}{a.email && ' · '}</span>
      {a.email && <><span className="account-email">{visible ? a.email : maskEmail(a.email)}</span>
        <button className="email-toggle" aria-label={toggle} title={toggle}
          onClick={() => setVisible(!visible)}><Icon name={visible ? 'eyeOff' : 'eye'}/></button></>}
    </small>}
    {error && <div role="alert">{error}</div>}
  </div>
}

function maskEmail(email:string) {
  const at = email.lastIndexOf('@')
  return at < 0 ? '••••' : Array.from(email.slice(0,at)).slice(0,2).join('')+'••••'+email.slice(at)
}

export function Accounts({data,error,refresh,version}: {data?:AccountList; error?:string; version:number; refresh:()=>void}) {
  const [step,setStep] = useState<AddStep>()
  const [remove,setRemove] = useState<Account>()
  const [failure,setFailure] = useState('')
  const [failures,setFailures] = useState<Record<string,string>>({})
  const [busy,setBusy] = useState(false)
  const now = useNow()
  async function quotas() {
    setBusy(true); setFailure('')
    try {setFailures((await request<{errors:Record<string,string>}>('/api/accounts/refresh',{})).errors || {})}
    catch (e) {setFailure(errorText(e))}
    finally {setBusy(false); refresh()}
  }
  const [orders,setOrders] = useState<Record<string,string[]>>({})
  const writes = useRef(Promise.resolve())
  const pending = useRef(0)
  useEffect(() => {
    if (pending.current === 0) setOrders({})
  },[data])
  function order(provider:string,rows:Account[],from:number,to:number) {
    const accounts = reordered(rows,from,to).map(a => a.account)
    setOrders(previous => ({...previous,[provider]:accounts}))
    pending.current++
    writes.current = writes.current.then(async () => {
      try {await request('/api/accounts/order',{provider,accounts},undefined,'PUT'); setFailure('')}
      catch (e) {
        setFailure(errorText(e))
        setOrders(previous => {
          if (previous[provider] !== accounts) return previous
          const next = {...previous}
          delete next[provider]
          return next
        })
      }
      finally {if (--pending.current === 0) refresh()}
    })
  }
  async function logout() {
    if (!remove) return
    setBusy(true); setFailure('')
    try {await request('/api/accounts/'+encodeURIComponent(remove.account),undefined,undefined,'DELETE'); setRemove(undefined)}
    catch (e) {setFailure(errorText(e))}
    finally {setBusy(false); refresh()}
  }
  const providers = data?.providers ?? []
  const add = () => setStep({page:'providers'})
  return <section aria-label="계정"><div className="s-head"><div className="s-end">
    <IconButton name="refresh" label="한도·잔액 다시 조회" disabled={busy} onClick={quotas}/>
    <button className="s-text" disabled={!data} onClick={add}><Icon name="plus"/>계정 추가</button></div></div>
    {(error || data?.order_error || failure) && <div className="banner err" role="alert">{error || data?.order_error || failure}</div>}
    {!data && !error && <p role="status">계정을 읽는 중…</p>}
    <CustomProviders version={version} refresh={refresh}/>
    {providers.map(p => {
      const rows = data!.accounts.filter(a => a.provider === p.id)
      if (!rows.length && p.id !== 'codex') return null
      if (orders[p.id]) {
        const rank = new Map(orders[p.id].map((account,i) => [account,i]))
        rows.sort((a,b) => (rank.get(a.account) ?? rows.length) - (rank.get(b.account) ?? rows.length))
      }
      return <section className="s-group" key={p.id}><div className="s-head"><h2>{p.name}</h2><small>{p.id === 'codex' ? '비공식 직접 연결' : p.transport==='cli' ? (p.isolation === 'theora-srt' ? 'CLI · 격리 모드에서 theora-srt · 한도는 응답 시 갱신' : 'CLI · 에이전트 자체 격리') : 'API · 격리 모드에서 theora-srt'}</small></div>
        {p.id === 'codex' && <><p className="s-note">{codexNotice}</p>
          {!rows.length && <button className="s-text" onClick={() => setStep(accountStep(p))}>ChatGPT 구독 추가</button>}</>}
        {rows.map((a,i) =>
        <div className="s-row s-account" data-order-row key={a.account || p.id}>
          {a.account && (a.kind !== 'cli' || p.multi_account) ? <OrderHandle label={accountName(a)+' 순서 변경'} index={i} count={rows.length} move={(from,to) => order(p.id,rows,from,to)}/> : <span className="s-grip-space"/>}
          <AccountIdentity account={a} provider={p} refresh={refresh}/>
          <div className="account-use"><AccountUsage a={a} now={now} add={() => setStep(accountStep(p))}/>
            {!a.auth_error && failures[a.account] && <p className="banner err" role="alert">{failures[a.account]}</p>}</div>
          {a.account && !p.id.startsWith('acp:') && <IconButton name="trash" className="s-hide" label={accountName(a)+' 제거'} onClick={() => setRemove(a)}/>}
        </div>)}</section>
    })}
    {step && <AccountDialog initial={step} login={data?.login} version={version} refresh={refresh} providers={providers} close={() => setStep(undefined)}
      registered={() => {setStep(undefined); refresh(); void quotas()}}/>}
    {remove && <SettingsDialog title={accountName(remove)+' 계정을 제거할까요?'} close={() => {if (!busy) setRemove(undefined)}} footer={<>
      <button className="s-text" onClick={() => setRemove(undefined)} disabled={busy}>취소</button>
      <button className="s-text danger" onClick={logout} disabled={busy}>제거</button></>}>
      <p className="s-note">{remove.kind === 'cli' && providers.find(p=>p.id === remove.provider)?.multi_account ? '이 계정의 CLI 폴더 전체(로그인·설정·외부 세션 포함)와 저장된 한도·잔액을 지웁니다.' : '이 계정의 인증 파일과 저장된 한도·잔액을 지웁니다.'}</p>{failure && <p role="alert">{failure}</p>}</SettingsDialog>}
  </section>
}
