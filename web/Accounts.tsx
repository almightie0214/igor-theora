import { useEffect, useRef, useState } from 'react'
import { accountName, errorText, request, roleName, subscriptionName, type Account, type AccountList, type AccountProvider } from './api'
import { AccountDialog, type AddStep } from './AccountDialog'
import { Companies, companiesOf, Ready, useAuto } from './Companies'
import { connectionOf } from './connection'
import { BalanceDialog, balanceConnection } from './ConsoleLogins'
import { customProvidersPath, endpointKind, endpointPlace, ownName, type CustomEndpoint } from './CustomProviders'
import { Icon, IconButton } from './icons'
import { sameModel, targetLabel } from './models'
import { OrderHandle, reordered, SettingsDialog } from './SettingsControls'
import { QuotaBars, useNow } from './Quota'
import { rolesPath, type RoleSettings, type Targets } from './roles'
import { Setting } from './Setting'
import { Loading } from './Loading'
import { useUsedModels } from './UsedModels'
import { useRead } from './useRead'
import { say } from './text'
import './companies.css'

/** A limit that holds for every model of the account is used up. */
const spent = (a:Account) => !!a.windows?.some(w => w.remaining_percent !== null && w.remaining_percent <= 0 && !w.label.includes(' · '))

function rejectionReason(raw:string) {
  try {
    const detail = JSON.parse(raw)
    const message = detail?.error?.message ?? detail?.message ?? detail?.error
    if (typeof message === 'string') return message
  } catch { /* The provider returned plain text. */ }
  return raw
}

function AccountUsage({a,now,add,balance,connected,busy}: {a:Account; now:number; add:()=>void; balance:()=>void; connected:boolean; busy:boolean}) {
  if (a.provider.startsWith('acp:')) return <div className="account-state">{a.auth_error || a.rejection?.reason || say('다른 프로그램 · 인증과 한도는 그 프로그램에서 확인')}</div>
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

function AccountIdentity({account:a, provider, endpoint, organization, refresh}: {account:Account; provider:AccountProvider; endpoint?:CustomEndpoint; organization?:string; refresh:()=>void}) {
  const [editing,setEditing] = useState(false)
  const [saving,setSaving] = useState(false)
  const [error,setError] = useState('')
  const [visible,setVisible] = useState(false)
  const label = ownName(accountName(a))
  const kind = a.kind === 'subscription' ? say('{name} · 직접 연결', {name: subscriptionName(a.provider)}) : a.kind === 'cli' ? (endpoint ? '' : connectionOf(provider)) : a.kind === 'no_key' ? say('키 없음') : a.kind === 'service_account' ? say('서비스 계정') : say('API 키')
  // A company shows its providers' accounts together, so each row names how it connects.
  const via = !endpoint && a.kind !== 'subscription' && (provider.name !== provider.group_name || provider.transport === 'cli') ? provider.name : ''
  const isolation = provider.transport !== 'cli' ? '' : provider.isolation === 'theora-srt' ? say('Theora 도구만 사용') : say('에이전트 자체 격리')
  const info = [via,kind,isolation,provider.judge_only && say('허락 판단 전용'),endpoint && endpointKind(endpoint)].filter(Boolean).join(' · ')
  async function save(value:string) {
    setEditing(false)
    const name = value.trim()
    if ((name || ownName(a.account)) === label) return
    setSaving(true)
    try {
      await request('/api/accounts/'+encodeURIComponent(a.account)+'/name',{provider:a.provider,name},undefined,'PUT')
      refresh()
    } catch (e) {setError(errorText(e))}
    finally {setSaving(false)}
  }
  const toggle = visible ? say('이메일 가리기') : say('이메일 보이기')
  return <div className="account-who">{spent(a) && <em className="s-device">{say('한도 다 씀')}</em>}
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
    {endpoint && <small className="account-place" title={endpointPlace(endpoint)}>{endpointPlace(endpoint)}</small>}
    {organization && organization !== label && <small><span className="priv">{organization}</span></small>}
    {a.logged_in && a.email && <small className="account-mail"><span className="account-email priv" title={visible ? a.email : undefined}>{visible ? a.email : maskEmail(a.email)}</span>
      <button className="email-toggle" aria-label={toggle} title={toggle}
        onClick={() => setVisible(!visible)}><Icon name={visible ? 'eyeOff' : 'eye'}/></button></small>}
    {error && <div role="alert">{error}</div>}
  </div>
}

/** What Theora wrote into the lists of the roles since the page was opened: each model, with the roles that it is for. */
function Written({version,go}: {version:number; go:(address:string)=>void}) {
  const now = useRead<RoleSettings>(rolesPath,version)?.data, [first,setFirst] = useState<Targets>()
  if (now && !first) setFirst(now.roles)
  if (now?.unsettled) return <p className="banner err" role="alert">{now.unsettled}</p>
  const added = new Map<string,string[]>()
  for (const role of first && now?.auto || []) for (const t of now!.roles[role])
    if (!first![role].some(had => sameModel(had,t))) {
      const name = targetLabel(t)
      added.set(name,[...added.get(name) ?? [],roleName(role)])
    }
  if (!added.size) return null
  return <p className="s-note" role="status">{say('역할마다 쓸 모델을 적어 두었습니다: {models}', {models: [...added].map(([model,roles]) => model+' ('+roles.join(' · ')+')').join(', ')})}{' '}
    <button type="button" className="s-text" onClick={() => go('/settings/models')}>{say('모델 설정')}</button></p>
}

function maskEmail(email:string) {
  const at = email.lastIndexOf('@')
  return at < 0 ? '••••' : Array.from(email.slice(0,at)).slice(0,2).join('')+'••••'+email.slice(at)
}

export function Accounts({data,error,refresh,version,go,first,start}: {data?:AccountList; error?:string; version:number; refresh:()=>void; go:(address:string)=>void
  /** Nothing was ever said here, so the page tells when all is there to begin. */ first:boolean; start:()=>void}) {
  const [step,setStep] = useState<AddStep>()
  const [remove,setRemove] = useState<Account>()
  const [balance,setBalance] = useState<string>()
  const [failure,setFailure] = useState('')
  const [failures,setFailures] = useState<Record<string,string>>({})
  const [busy,setBusy] = useState(false)
  const now = useNow()
  const {auto,error:unread,save} = useAuto(version,refresh,setFailure)
  const custom = useRead<{custom_providers:CustomEndpoint[]}>(customProvidersPath,version), endpoints = custom?.data?.custom_providers ?? []
  // Reading them has the list of a new account looked up, and tells why one could not be read.
  const models = useUsedModels(version)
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
  const providers = data?.providers ?? [], accounts = data?.accounts ?? []
  const consoles = data?.consoles ?? []
  const forget = (id:string) => request(customProvidersPath,{custom_providers:endpoints.filter(e => e.id !== id)},undefined,'PUT')
  async function forgetAddress(id:string) {
    setBusy(true); setFailure('')
    try {await forget(id)} catch (e) {setFailure(errorText(e))} finally {setBusy(false); refresh()}
  }
  // The address goes with its last account. A role that still names it keeps it, and the server says so.
  async function logout() {
    if (!remove) return
    const {account,provider} = remove, last = endpoints.some(e => e.id === provider) && accounts.filter(a => a.provider === provider).length === 1
    setBusy(true); setFailure('')
    try {
      if (!provider.startsWith('acp:')) await request('/api/accounts/'+encodeURIComponent(account),undefined,undefined,'DELETE')
      setRemove(undefined)
      if (last) await forget(provider)
    } catch (e) {setFailure(errorText(e))}
    finally {setBusy(false); refresh()}
  }
  function openBalance(a:Account) {
    // An existing login may already cover a key whose organization has not been queried yet.
    if (consoles.length && !a.organization_id && !failures[a.account]) void quotas()
    else setBalance(a.account)
  }
  const provider = (id:string) => providers.find(p => p.id === id)!
  const companies = data && auto ? companiesOf(data,auto,endpoints) : []
  const cleanup = consoles.length > 0 && !accounts.some(a => a.provider === 'anthropic' && a.logged_in && !a.rejection)
  function row(a:Account,i:number,group:string,rows:Account[]) {
    const connection = balanceConnection(consoles,a), name = ownName(accountName(a))
    const ordered = rows.filter(a => a.account).length > 1 && !!a.account
    return <div className="s-account" data-order-row={ordered || undefined} key={a.provider+'/'+a.account}>
      <div className="account-id">{ordered && <OrderHandle label={say('{name} 순서 변경', {name})} index={i} count={rows.length} move={(from,to) => order(group,rows,from,to)}/>}
        <AccountIdentity account={a} provider={provider(a.provider)} endpoint={endpoints.find(e => e.id === a.provider)} organization={connection?.organization.name} refresh={refresh}/></div>
      <div className="account-use"><AccountUsage a={a} now={now} busy={busy} connected={!!connection} add={() => setStep(accountStep(provider(a.provider)))} balance={() => openBalance(a)}/>
        {!a.auth_error && failures[a.account] && <p className="banner err" role="alert">{failures[a.account]}</p>}</div>
      {a.account ? <IconButton name="trash" className="s-hide" label={say('{name} 제거', {name})} onClick={() => setRemove(a)}/> : <span/>}
    </div>
  }
  /** An address whose accounts are gone, or never came. */
  const bare = (e:CustomEndpoint) => <div className="s-account" key={e.id}>
    <div className="account-id"><div className="account-who"><b>{say('계정 없음')}</b><small>{endpointKind(e)}</small><small className="account-place" title={endpointPlace(e)}>{endpointPlace(e)}</small></div></div>
    <div className="account-use"><div className="account-state"><button className="s-text" onClick={() => setStep({page:'key',provider:e.id})}>{say('키 등록')}</button></div></div>
    <IconButton name="trash" className="s-hide" label={say('{name} 주소 삭제', {name: ownName(e.id)})} disabled={busy} onClick={() => void forgetAddress(e.id)}/></div>
  function rowsOf({group,rows}: {group:string; rows:Account[]}) {
    const endpoint = endpoints.find(e => e.id === group), rank = new Map(orders[group]?.map((account,i) => [account,i]))
    const ranked = rows.toSorted((a,b) => (rank.get(a.account) ?? rows.length) - (rank.get(b.account) ?? rows.length))
    return rows.length || !endpoint ? ranked.map((a,i) => row(a,i,group,ranked)) : bare(endpoint)
  }
  const wrong = error || unread || custom?.error || data?.order_error || failure, many = (auto?.companies.length ?? 0) > 1
  return <section aria-label={say('계정')} data-setting="accounts">
    {wrong && <div className="banner err" role="alert">{wrong}</div>}
    {data?.console_error && <p className="banner err" role="alert">{data.console_error}</p>}
    <section className="s-group" aria-label={say('계정 추가와 조회')}><div className="s-head"><h2>{say('계정 추가와 조회')}</h2></div>
      <Setting of="addAccount" note={data && !accounts.length ? say('쓰고 있는 서비스를 하나만 연결해도 바로 시작할 수 있습니다') : say('구독, API 키, 직접 정한 서버나 프로그램')}>
        <button type="button" className={data && !accounts.length ? 'btn primary s-end' : 'btn s-end'} disabled={!data} onClick={() => setStep({page:'providers'})}><Icon name="plus"/>{say('계정 추가')}</button></Setting>
      {accounts.length > 0 && <Setting of="limits"><span className="s-end">{cleanup && <button type="button" className="btn" onClick={() => setBalance('')}>{say('잔액 연결 관리')}</button>}
        <button type="button" className="btn" aria-label={say('한도·잔액 다시 조회')} disabled={busy} onClick={() => void quotas()}><Icon name="refresh" className={busy ? 'spin' : ''}/>{say('다시 조회')}</button></span></Setting>}
    </section>
    <section className="s-group" aria-label={say('연결한 계정')}><div className="s-head" data-setting="companies"><h2>{say('연결한 계정')}</h2>{many && <small>{say('위에서부터 차례로 사용')}</small>}</div>
      {(!data || !auto) && !wrong && <Loading label={say('계정을 읽는 중…')}/>}
      {data && auto && (companies.length ? <Companies shown={companies} auto={auto} models={models?.data} save={save} rows={rowsOf}/> : <p className="s-note">{say('아직 없습니다. 연결하면 쓸 모델까지 저절로 정해집니다.')}</p>)}
      <Written version={version} go={go}/>
      {first && auto && <Ready auto={auto} shown={companies} start={start} go={go}/>}
    </section>
    {balance !== undefined && <BalanceDialog account={balance ? accounts.find(a => a.account === balance) : undefined} logins={consoles}
      close={() => setBalance(undefined)} refresh={refresh} registered={() => void quotas()}/>}
    {step && <AccountDialog initial={step} login={data?.login} version={version} refresh={refresh} providers={providers} close={() => setStep(undefined)}
      registered={() => {setStep(undefined); refresh(); void quotas()}}/>}
    {remove && <SettingsDialog title={say('{name} 계정을 제거할까요?', {name: ownName(accountName(remove))})} close={() => {if (!busy) setRemove(undefined)}} footer={<>
      <button className="s-text" onClick={() => setRemove(undefined)} disabled={busy}>{say('취소')}</button>
      <button className="s-text danger" onClick={logout} disabled={busy}>{say('제거')}</button></>}>
      <p className="s-note">{remove.provider.startsWith('acp:') ? say('적어 둔 명령을 지웁니다. 그 프로그램의 로그인은 그대로입니다.') : remove.provider.startsWith('custom:') ? say('이 계정의 키와 저장된 한도·잔액을 지웁니다. 마지막 계정이면 적어 둔 주소도 지웁니다.')
        : remove.kind === 'cli' && provider(remove.provider).multi_account ? say('이 계정의 프로그램 폴더 전체(로그인·설정·외부 세션 포함)와 저장된 한도·잔액을 지웁니다.') : say('이 계정의 인증 파일과 저장된 한도·잔액을 지웁니다.')}</p>{failure && <p role="alert">{failure}</p>}</SettingsDialog>}
  </section>
}
