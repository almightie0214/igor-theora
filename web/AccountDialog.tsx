import { useEffect, useRef, useState } from 'react'
import { errorText, request, subscriptionName, type AccountLogin, type AccountProvider } from './api'
import { CustomProviderFields, customEndpointFromForm, customProvidersPath, type CustomEndpoint } from './CustomProviders'
import { Icon } from './icons'
import { SubscriptionLogin } from './SubscriptionLogin'
import { SettingsDialog } from './SettingsControls'
import { useRead } from './useRead'
import { say } from './text'

export type AddStep =
  | {page:'providers'|'custom-api'|'custom-acp'; provider?:never; group?:never}
  | {page:'group'; group:string; provider?:never}
  | {page:'key'|'service'|'cli'|'subscription'|'browser'|'device'; provider:string; group?:never}

export const codexNotice = say('codex는 ChatGPT 구독에 OAuth로 직접 연결하는 비공식 방식입니다. Theora가 로그인 토큰을 저장하고 갱신합니다. codex-cli는 공식 Codex CLI를, openai는 공식 API 키를 사용합니다.')

const claudeNotice = say('Claude 구독에 직접 연결하는 비공식 방식입니다. Theora가 로그인 토큰을 저장하고 갱신하며, 요청에 Claude Code의 버전과 식별 정보를 사용합니다. 공식 Claude Code CLI와 Anthropic API 키는 별도 연결입니다.')

type Method = {id:string; title:string; detail:string; step:AddStep}
type VendorGroup = {id:string; name:string; badge?:string; methods:Method[]}


function providerMethods(item: AccountProvider): Method[] {
  const out: Method[] = []
  if (subscriptionName(item.id)) out.push({id:item.id+':sub', title:item.name, detail:say('구독 로그인 · 비공식 직접 연결'), step:{page:'subscription', provider:item.id}})
  if (item.transport === 'cli') out.push({id:item.id+':cli', title:item.name, detail:say('CLI 로그인'), step:{page:'cli', provider:item.id}})
  if (item.key) out.push({id:item.id+':key', title:item.name, detail:item.judge_only ? say('판정 전용 · API 키') : say('API 키'), step:{page:'key', provider:item.id}})
  if (item.service_account) out.push({id:item.id+':sa', title:item.name, detail:say('서비스 계정'), step:{page:'service', provider:item.id}})
  return out
}

function buildGroups(providers: AccountProvider[]): VendorGroup[] {
  const listed = providers.filter(item => !item.id.startsWith('acp:'))
  const groups: VendorGroup[] = []
  const customMethods: Method[] = []
  for (const group of new Set(listed.filter(item => !item.id.startsWith('custom:')).map(item => item.group))) {
    const members = listed.filter(item => item.group === group)
    const methods = members.flatMap(providerMethods)
    if (methods.length) groups.push({id:group, name:members[0].group_name, badge:members.every(m => m.judge_only) ? say('판정 전용') : undefined, methods})
  }
  for (const item of listed) if (item.id.startsWith('custom:')) customMethods.push(...providerMethods(item))
  customMethods.push(
    {id:'custom:api', title:say('사용자 지정 API'), detail:say('호환 서버 주소 추가'), step:{page:'custom-api'}},
    {id:'custom:acp', title:say('사용자 지정 ACP'), detail:say('로컬 에이전트 명령 추가'), step:{page:'custom-acp'}},
  )
  groups.push({id:'custom', name:say('사용자 지정'), methods:customMethods})
  return groups
}

type Props = {initial:AddStep; login?:AccountLogin; version:number; refresh:()=>void; providers:AccountProvider[]; close:()=>void; registered:()=>void}

export function AccountDialog({initial,providers,close,registered,login,version,refresh}:Props) {
  const [step,setStep] = useState(initial)
  const [history,setHistory] = useState<AddStep[]>([])
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const secret = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null)
  const customPage = step.page === 'custom-api' || step.page === 'custom-acp'
  const custom = useRead<{custom_providers:CustomEndpoint[]}>(customPage ? customProvidersPath : '', version)
  // The key or JSON field takes focus when its page shows. This runs after the dialog has opened and noted its opener;
  // autoFocus would focus the field first and leave the field as the opener focus returns to.
  useEffect(() => { secret.current?.focus() }, [step.page])
  const groups = buildGroups(providers)
  const activeGroup = step.page === 'group' ? groups.find(g => g.id === step.group) : undefined
  const p = providers.find(item => item.id === step.provider)
  function forward(next:AddStep) {
    setError('')
    setHistory(prev => [...prev, step])
    setStep(next)
  }
  function back() {
    setError('')
    setStep(history.at(-1) ?? {page:'providers'})
    setHistory(prev => prev.slice(0,-1))
  }
  async function save() {
    const field = secret.current
    if (p && step.page==='cli') {
      setBusy(true); setError('')
      try {await request('/api/accounts',{provider:p.id}); registered()}
      catch(e) {setError(errorText(e))} finally {setBusy(false)}
      return
    }
    if (!field || !p) return
    if (!field.value.trim() && !p.optional_key) {setError(step.page === 'service' ? say('서비스 계정 JSON을 입력하세요') : say('API 키를 입력하세요')); field.focus(); return}
    let credential: {key:string} | {service_account:unknown}
    if (step.page === 'service') {
      try {credential = {service_account:JSON.parse(field.value)}}
      catch {setError(say('서비스 계정 JSON을 확인하세요')); return}
    } else credential = {key:field.value.trim()}
    field.value = ''
    setBusy(true); setError('')
    try {
      await request('/api/accounts',{provider:p.id,...credential})
      registered()
    } catch (e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  async function saveCustom(form: HTMLFormElement) {
    const list = custom?.data?.custom_providers
    if (!list) return
    const next = [...list, customEndpointFromForm(form, step.page === 'custom-acp')]
    setBusy(true); setError('')
    try {
      await request(customProvidersPath,{custom_providers:next},undefined,'PUT')
      refresh(); close()
    } catch (e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  function dismiss() {if (!busy) close()}
  if (step.page === 'browser' || step.page === 'device') return <SubscriptionLogin id={step.provider} provider={p}
    device={step.page === 'device'} existing={login} version={version} close={close} refresh={refresh}/>
  const title = step.page === 'providers' ? say('계정 추가')
    : step.page === 'group' ? (activeGroup?.name || say('연결 방식'))
    : step.page === 'custom-api' ? say('사용자 지정 API 추가')
    : step.page === 'custom-acp' ? say('사용자 지정 ACP 추가')
    : (p?.name || step.provider)+' '+(step.page === 'subscription' ? say('구독 로그인') : step.page === 'cli' ? say('CLI 로그인') : step.page === 'service' ? say('서비스 계정') : say('API 키'))
  const secretPage = step.page === 'key' || step.page === 'service'
  const hasBack = history.length > 0
  return <SettingsDialog title={title} close={dismiss} footer={<>
    {hasBack ? <button className="s-text" disabled={busy} onClick={back}>{say('뒤로')}</button>
      : <button className="s-text" onClick={dismiss} disabled={busy}>{say('취소')}</button>}
    {step.page === 'cli' && <button className="s-text primary" onClick={save} disabled={busy}>{busy ? say('로그인 중…') : say('공식 CLI 로그인')}</button>}
    {secretPage && <button className="s-text primary" onClick={save} disabled={busy}>{say('저장')}</button>}
    {customPage && <button className="s-text primary" type="submit" form="custom-provider" disabled={busy || !custom?.data}>{say('저장')}</button>}
  </>}>
    {step.page === 'providers' && <div className="provider-list">{groups.map(g =>
      <button key={g.id} className="provider-pick" onClick={() => forward(g.methods.length === 1 ? g.methods[0].step : {page:'group', group:g.id})}>
        <b>{g.name}</b>{g.badge && <small>{g.badge}</small>}<Icon name="chev"/>
      </button>)}</div>}
    {step.page === 'group' && activeGroup && <div className="provider-list">{activeGroup.methods.map(m =>
      <button key={m.id} className="provider-pick" onClick={() => forward(m.step)}>
        <span className="provider-pick-text"><b>{m.title}</b><small>{m.detail}</small></span><Icon name="chev"/>
      </button>)}</div>}
    {step.page === 'subscription' && <>
      <p className="s-note">{step.provider === 'claude' ? claudeNotice : codexNotice}</p>
      <div className="s-row">
        <button className="s-text primary" onClick={() => forward({page:'browser',provider:step.provider})}>{say('브라우저 로그인')}</button>
        {step.provider === 'codex' && <button className="s-text" onClick={() => forward({page:'device',provider:step.provider})}>{say('기기 코드 로그인')}</button>}
      </div>
    </>}
    {step.page === 'cli' && <p className="s-note">{say('설치한 공식 명령으로 이 컴퓨터에서 로그인합니다. 브라우저가 열리지 않으면 터미널에서 theora login {id} 명령을 실행하세요.', {id: step.provider})}{' '}{p?.multi_account ? say('로그인마다 별도 계정을 추가합니다. 계정 순서대로 시도합니다.') : say('단일 계정만 지원합니다.')}</p>}
    {p?.optional_key && <p className="s-note">{say('인증이 필요 없는 서버는 API 키를 비워 두고 저장하세요.')}</p>}
    {step.page === 'service' && <label className="s-field">{say('서비스 계정 JSON')}<textarea ref={node => {secret.current=node}} spellCheck={false} autoComplete="off"/></label>}
    {step.page === 'key' && <label className="s-field">{say('API 키')}<input type="password" ref={node => {secret.current=node}} autoComplete="off"/></label>}
    {customPage && <form id="custom-provider" onSubmit={e => {e.preventDefault(); void saveCustom(e.currentTarget)}}>
      <CustomProviderFields acp={step.page === 'custom-acp'}/>
    </form>}
    {(error || (customPage && custom?.error)) && <p className="banner err" role="alert">{error || custom?.error}</p>}
  </SettingsDialog>
}
