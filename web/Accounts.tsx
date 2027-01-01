import { useEffect, useRef, useState } from 'react'
import { accountName, errorText, request, subscriptionName, type Account, type AccountList, type AccountProvider } from './api'
import { AccountDialog, codexNotice, type AddStep } from './AccountDialog'
import { BalanceDialog, balanceConnection } from './ConsoleLogins'
import { CustomProviders } from './CustomProviders'
import { Icon, IconButton } from './icons'
import { OrderHandle, reordered, SettingsDialog } from './SettingsControls'
import { QuotaBars, useNow } from './Quota'
import { Setting } from './Setting'
import { Loading } from './Loading'
import { say } from './text'

function rejectionReason(raw:string) {
  try {
    const detail = JSON.parse(raw)
    const message = detail?.error?.message ?? detail?.message ?? detail?.error
    if (typeof message === 'string') return message
  } catch { /* The provider returned plain text. */ }
  return raw
}

function AccountUsage({a,now,add,balance,connected,busy}: {a:Account; now:number; add:()=>void; balance:()=>void; connected:boolean; busy:boolean}) {
  if (a.provider.startsWith('acp:')) return <div className="account-state">{a.auth_error || a.rejection?.reason || say('명령 연결 · 인증과 한도는 에이전트에서 확인')}</div>
  if (a.auth_error) return <div className="account-state auth-error"><i className="dot err"/><span>{a.auth_error}</span></div>
  if (a.rejection) return <div className="account-state"><i className="dot err"/>
    {[say('거부됨'),a.rejection.status,rejectionReason(a.rejection.reason)].filter(Boolean).join(' ')}<button className="s-text" onClick={add}>{say('다시 로그인')}</button></div>
  if (!a.logged_in) return <div className="account-state">{say('계정 없음')}<button className="s-text" onClick={add}>{say('추가')}</button></div>
  return <>{!!a.windows?.length && <QuotaBars windows={a.windows} now={now}/>}
    {a.provider === 'anthropic' ? <button className="account-state account-balance" onClick={balance} disabled={busy} title={say('잔액 조회 설정')}>
      {connected && a.credits ? <>{say('잔액')}{' '}<b className="priv">{a.credits}</b></> : busy ? say('잔액 조회 중…') : say('잔액 조회')}</button>
      : a.credits && <div className="account-state">{say('잔액')}{' '}<b className="priv">{a.credits}</b></div>}</>
}

function accountStep(p:AccountProvider):AddStep {
  return {provider:p.id,page:subscriptionName(p.id) ? 'subscription' : p.transport==='cli' ? 'cli' : p.service_account ? 'service' : 'key'}
}

function AccountIdentity({account:a, provider, organization, refresh}: {account:Account; provider:AccountProvider; organization?:string; refresh:()=>void}) {
  const [editing,setEditing] = useState(false)
  const [saving,setSaving] = useState(false)
  const [error,setError] = useState('')
  const [visible,setVisible] = useState(false)
  const label = accountName(a)
  const kind = a.kind === 'subscription' ? say('{name} · 직접 연결', {name: subscriptionName(a.provider)}) : a.kind === 'cli' ? (a.provider.startsWith('acp:') ? say('사용자 지정 ACP') : say('구독 한도')) : a.kind === 'no_key' ? say('키 없음') : a.kind === 'service_account' ? say('서비스 계정') : say('API 키')
  // A company shows its providers' accounts together, so each row names how it connects.
  const via = a.kind !== 'subscription' && (provider.name !== provider.group_name || provider.transport === 'cli') ? provider.name : ''
  const isolation = provider.transport === 'cli' && provider.isolation !== 'theora-srt' && !a.provider.startsWith('acp:') ? say('에이전트 자체 격리') : ''
  const info = [via,kind,isolation,provider.judge_only && say('판정 전용')].filter(Boolean).join(' · ')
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
  const toggle = visible ? say('이메일 가리기') : say('이메일 보이기')
  return <div className="account-who">
    {editing ? <input className="account-edit" aria-label={say('계정 이름')} autoFocus defaultValue={label} onFocus={e => e.target.select()}
      onBlur={e => void save(e.target.value)}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing) return
        if (e.key === 'Enter') {e.preventDefault(); e.currentTarget.blur()}
        if (e.key === 'Escape') {
          e.preventDefault(); e.stopPropagation()
          e.currentTarget.value = label
          e.currentTarget.blur()
        }
      }}/> : a.account && (a.kind !== 'cli' || provider.multi_account) ? <button className="account-name priv" title={say('{label} 이름 바꾸기', {label})} disabled={saving}
        onClick={() => {setError(''); setEditing(true)}}>{label}</button> : <b className="priv">{label}</b>}
    {a.logged_in && info && <small className="account-info">{info}</small>}
    {organization && organization !== label && <small><span className="priv">{organization}</span></small>}
    {a.logged_in && a.email && <small className="account-mail"><span className="account-email priv" title={visible ? a.email : undefined}>{visible ? a.email : maskEmail(a.email)}</span>
      <button className="email-toggle" aria-label={toggle} title={toggle}
        onClick={() => setVisible(!visible)}><Icon name={visible ? 'eyeOff' : 'eye'}/></button></small>}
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
  const [balance,setBalance] = useState<string>()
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
  function order(group:string,rows:Account[],from:number,to:number) {
    const accounts = reordered(rows,from,to).map(a => a.account)
    setOrders(previous => ({...previous,[group]:accounts}))
    pending.current++
    writes.current = writes.current.then(async () => {
      try {await request('/api/accounts/order',{group,accounts},undefined,'PUT'); setFailure('')}
      catch (e) {
        setFailure(errorText(e))
        setOrders(previous => {
          if (previous[group] !== accounts) return previous
          const next = {...previous}
          delete next[group]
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
  const consoles = data?.consoles ?? []
  function openBalance(a:Account) {
    // An existing login may already cover a key whose organization has not been queried yet.
    if (consoles.length && !a.organization_id && !failures[a.account]) void quotas()
    else setBalance(a.account)
  }
  const add = () => setStep({page:'providers'})
  return <section aria-label={say('계정')} data-setting="accounts">
    {(error || data?.order_error || failure) && <div className="banner err" role="alert">{error || data?.order_error || failure}</div>}
    {!data && !error && <Loading label={say('계정을 읽는 중…')}/>}
    {[...new Set(providers.map(p => p.group))].map(group => {
      // Calls try a company's accounts in this order, whichever provider each signs in to.
      const members = providers.filter(p => p.group === group)
      const of = (a:Account) => members.find(p => p.id === a.provider)!
      const rows = data!.accounts.filter(a => members.some(p => p.id === a.provider))
      const codex = members.find(p => p.id === 'codex')
      const anthropic = members.some(p => p.id === 'anthropic')
      const cleanup = anthropic && consoles.length > 0 && !rows.some(a => a.provider === 'anthropic' && a.logged_in && !a.rejection)
      if (!rows.length && !codex && !cleanup && !(anthropic && data!.console_error)) return null
      if (orders[group]) {
        const rank = new Map(orders[group].map((account,i) => [account,i]))
        rows.sort((a,b) => (rank.get(a.account) ?? rows.length) - (rank.get(b.account) ?? rows.length))
      }
      const ordered = rows.filter(a => a.account).length > 1
      return <section className="s-group" key={group} aria-label={members[0].group_name}><div className="s-head"><h2>{members[0].group_name}</h2>
        {ordered && <small>{say('위에서부터 차례로 사용')}</small>}
        <span className="s-end">{cleanup && <button type="button" className="btn" onClick={() => setBalance('')}>{say('잔액 연결 관리')}</button>}
          {!group.includes(':') && <button type="button" className="btn" aria-label={say('{name} 계정 추가', {name: members[0].group_name})} onClick={() => setStep({page:'group',group})}><Icon name="plus"/>{say('추가')}</button>}</span></div>
        {anthropic && data!.console_error && <p className="banner err" role="alert">{data!.console_error}</p>}
        {codex && <><p className="s-note">{codexNotice}</p>
          {!rows.some(a => a.provider === 'codex') && <button type="button" className="btn" onClick={() => setStep(accountStep(codex))}>{say('ChatGPT 구독 추가')}</button>}</>}
        {rows.map((a,i) => {
          const connection = balanceConnection(consoles,a)
          return <div className="s-row s-account" data-order-row key={a.provider+'/'+a.account}>
            {ordered && a.account && !a.provider.startsWith('acp:') ? <OrderHandle label={say('{name} 순서 변경', {name: accountName(a)})} index={i} count={rows.length} move={(from,to) => order(group,rows,from,to)}/> : <span className="s-grip-space"/>}
            <AccountIdentity account={a} provider={of(a)} organization={connection?.organization.name} refresh={refresh}/>
            <div className="account-use"><AccountUsage a={a} now={now} busy={busy} connected={!!connection} add={() => setStep(accountStep(of(a)))} balance={() => openBalance(a)}/>
              {!a.auth_error && failures[a.account] && <p className="banner err" role="alert">{failures[a.account]}</p>}</div>
            {a.account && !a.provider.startsWith('acp:') && <IconButton name="trash" className="s-hide" label={say('{name} 제거', {name: accountName(a)})} onClick={() => setRemove(a)}/>}
          </div>
        })}</section>
    })}
    <CustomProviders version={version} refresh={refresh}/>
    <section className="s-group"><div className="s-head"><h2>{say('계정 더하기와 조회')}</h2></div>
      <Setting of="addAccount" note={say('처음 쓰는 회사나 직접 정한 서버')}><button type="button" className="btn s-end" disabled={!data} onClick={add}><Icon name="plus"/>{say('계정 추가')}</button></Setting>
      <Setting of="limits"><button type="button" className="btn s-end" aria-label={say('한도·잔액 다시 조회')} disabled={busy} onClick={() => void quotas()}><Icon name="refresh" className={busy ? 'spin' : ''}/>{say('다시 조회')}</button></Setting>
    </section>
    {balance !== undefined && <BalanceDialog account={balance ? data?.accounts.find(a => a.account === balance) : undefined} logins={consoles}
      close={() => setBalance(undefined)} refresh={refresh} registered={() => void quotas()}/>}
    {step && <AccountDialog initial={step} login={data?.login} version={version} refresh={refresh} providers={providers} close={() => setStep(undefined)}
      registered={() => {setStep(undefined); refresh(); void quotas()}}/>}
    {remove && <SettingsDialog title={say('{name} 계정을 제거할까요?', {name: accountName(remove)})} close={() => {if (!busy) setRemove(undefined)}} footer={<>
      <button className="s-text" onClick={() => setRemove(undefined)} disabled={busy}>{say('취소')}</button>
      <button className="s-text danger" onClick={logout} disabled={busy}>{say('제거')}</button></>}>
      <p className="s-note">{remove.kind === 'cli' && providers.find(p=>p.id === remove.provider)?.multi_account ? say('이 계정의 CLI 폴더 전체(로그인·설정·외부 세션 포함)와 저장된 한도·잔액을 지웁니다.') : say('이 계정의 인증 파일과 저장된 한도·잔액을 지웁니다.')}</p>{failure && <p role="alert">{failure}</p>}</SettingsDialog>}
  </section>
}
