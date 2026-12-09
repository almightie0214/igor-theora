import { useEffect, useRef, useState } from 'react'
import { errorText, request, type Account, type AccountList, type AccountProvider } from './api'
import { AccountDialog, type AddStep } from './AccountDialog'
import { Icon, IconButton } from './icons'
import { OrderHandle, reordered, SettingsDialog } from './SettingsControls'

function until(at:string | null,now:number) {
  if (!at) return ''
  const minutes = Math.ceil((Date.parse(at)-now)/60000)
  if (minutes <= 0) return '지금'
  if (minutes < 60) return minutes+'분 뒤'
  const hours = Math.floor(minutes/60)
  return hours >= 24 ? Math.floor(hours/24)+'일 '+hours%24+'시간 뒤' : hours+'시간 '+minutes%60+'분 뒤'
}

function rejectionReason(raw:string) {
  try {
    const detail = JSON.parse(raw)
    const message = detail?.error?.message ?? detail?.message ?? detail?.error
    if (typeof message === 'string') return message
  } catch { /* The provider returned plain text. */ }
  return raw
}

function AccountUsage({a,now,add}: {a:Account; now:number; add:()=>void}) {
  if (a.auth_error) return <div className="account-state auth-error"><i className="dot err"/><span>{a.auth_error}</span></div>
  if (!a.logged_in) return <div className="account-state">계정 없음<button className="s-text" onClick={add}>추가</button></div>
  if (a.rejection) return <div className="account-state"><i className="dot err"/>
    {['거부됨',a.rejection.status,rejectionReason(a.rejection.reason)].filter(Boolean).join(' ')}<button className="s-text" onClick={add}>다시 로그인</button></div>
  if (a.kind !== 'subscription') return a.credits ? <div className="account-state">잔액 <b>{a.credits}</b></div> : null
  return <>{a.windows?.map((w,i) => {
    const used = w.remaining_percent == null ? null : Math.max(0,Math.min(100,100-w.remaining_percent))
    const when = until(w.resets_at,now)
    const reset = when && (used === 100 ? when+'까지 건너뜀' : when+' 초기화')
    return <div className="quota-window" key={i} title={reset}><span>{w.label}</span>
      {used !== null && <><span className="quota-bar" role="img" aria-label={w.label+' '+Math.round(used)+'% 사용'}><i className={used===100 ? 'full' : used>=70 ? 'warn' : ''}
        style={{width:used+'%'}}/></span><b>{Math.round(used)}% 사용</b></>}
      {reset && <time dateTime={w.resets_at || undefined}>{reset}</time>}
    </div>
  })}</>
}

function accountStep(p:AccountProvider,a:Account):AddStep {
  if (a.logged_in) return {provider:p.id,page:a.kind === 'subscription' ? 'login' : a.kind === 'service_account' ? 'service' : 'key'}
  if (p.login && p.key) return {page:'providers',provider:p.id}
  return {provider:p.id,page:p.service_account ? 'service' : p.login ? 'login' : 'key'}
}

export function Accounts({data,error,refresh,version}: {data?:AccountList; error?:string; version:number; refresh:()=>void}) {
  const [step,setStep] = useState<AddStep>()
  const [remove,setRemove] = useState<Account>()
  const [failure,setFailure] = useState('')
  const [failures,setFailures] = useState<Record<string,string>>({})
  const [busy,setBusy] = useState(false)
  const [now,setNow] = useState(Date.now)
  useEffect(() => {const id = setInterval(() => setNow(Date.now()),60000); return () => clearInterval(id)},[])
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
  const add = () => setStep(data?.login && !data.login.error ? {page:'login',provider:data.login.provider} : {page:'providers'})
  return <section aria-labelledby="accounts-heading"><div className="s-head"><h2 id="accounts-heading">계정</h2><div className="s-end">
    <IconButton name="refresh" label="한도·잔액 다시 조회" disabled={busy} onClick={quotas}/>
    <button className="s-text" disabled={!data} onClick={add}><Icon name="plus"/>계정 추가</button></div></div>
    {(error || data?.order_error || failure) && <div className="banner err" role="alert">{error || data?.order_error || failure}</div>}
    {!data && !error && <p role="status">계정을 읽는 중…</p>}
    {providers.map(p => {
      const rows = data!.accounts.filter(a => a.provider === p.id)
      if (!rows.length) return null
      if (orders[p.id]) {
        const rank = new Map(orders[p.id].map((account,i) => [account,i]))
        rows.sort((a,b) => (rank.get(a.account) ?? rows.length) - (rank.get(b.account) ?? rows.length))
      }
      return <section className="s-group" key={p.id}><h3>{p.name}</h3>{rows.map((a,i) =>
        <div className="s-row s-account" data-order-row key={a.account || p.id}>
          {a.account ? <OrderHandle label={a.account+' 순서 변경'} index={i} count={rows.length} move={(from,to) => order(p.id,rows,from,to)}/> : <span className="s-grip-space"/>}
          <div className="account-who"><b>{a.account || p.id}</b>{a.logged_in && <small>{[a.kind==='subscription' ? '구독' : a.kind==='service_account' ? '서비스 계정' : 'API 키',
            a.kind==='subscription' ? a.plan : '',p.judge_only ? '판정 전용' : '',a.email].filter(Boolean).join(' · ')}</small>}</div>
          <div className="account-use"><AccountUsage a={a} now={now} add={() => setStep(accountStep(p,a))}/>
            {!a.auth_error && failures[a.account] && <p className="banner err" role="alert">{failures[a.account]}</p>}</div>
          {a.account && <IconButton name="trash" className="s-hide" label={a.account+' 제거'} onClick={() => setRemove(a)}/>}
        </div>)}</section>
    })}
    {step && <AccountDialog version={version} initial={step} providers={providers} login={data?.login} close={() => setStep(undefined)} refresh={refresh}
      registered={() => {setStep(undefined); refresh(); void quotas()}}/>}
    {remove && <SettingsDialog title={remove.account+' 계정을 제거할까요?'} close={() => {if (!busy) setRemove(undefined)}} footer={<>
      <button className="s-text" onClick={() => setRemove(undefined)} disabled={busy}>취소</button>
      <button className="s-text danger" onClick={logout} disabled={busy}>제거</button></>}>
      <p className="s-note">이 계정의 인증 파일과 저장된 한도·잔액을 지웁니다.</p>{failure && <p role="alert">{failure}</p>}</SettingsDialog>}
  </section>
}
