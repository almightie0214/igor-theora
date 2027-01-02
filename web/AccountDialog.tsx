import { useEffect, useRef, useState, type ReactNode } from 'react'
import { dismissAccountLogin, errorText, request, subscriptionName, type AccountLogin, type AccountProvider } from './api'
import { CustomProviderFields, customEndpointFromForm, customProvidersPath, ownName, type CustomEndpoint } from './CustomProviders'
import { Icon, copyWords } from './icons'
import { Link } from './Link'
import { SubscriptionLogin } from './SubscriptionLogin'
import { SettingsDialog } from './SettingsControls'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'
import { say } from './text'

export type AddStep =
  | {page:'providers'|'judge'|'custom-api'|'custom-acp'; provider?:never; group?:never}
  | {page:'group'|'keypick'; group:string; provider?:never}
  | {page:'key'|'service'|'cli'|'subscription'|'browser'|'device'; provider:string; group?:never}

/** What a person knows each company by. */
const products: Record<string,string> = {openai:'ChatGPT', anthropic:'Claude', google:'Gemini', xai:'Grok', meta:'Muse'}

type Company = {
  id: string
  name: string
  hint?: string
  subscription?: AccountProvider
  program?: AccountProvider
  keys: AccountProvider[]
}

function companyOf(providers: AccountProvider[], id: string): Company {
  const members = providers.filter(item => item.group === id && !item.id.startsWith('custom:') && !item.id.startsWith('acp:') && !item.by_address && !item.judge_only)
  return {
    id, name: members[0]?.group_name || id, hint: products[id],
    subscription: members.find(item => !!subscriptionName(item.id)),
    program: members.find(item => item.transport === 'cli'),
    keys: members.filter(item => item.key || item.service_account),
  }
}

function companiesOf(providers: AccountProvider[]): Company[] {
  // A service reached by its address is not offered by name. Its accounts that were connected so go on as custom.
  const listed = providers.filter(item => !item.id.startsWith('acp:') && !item.by_address && !item.judge_only && !item.id.startsWith('custom:'))
  const out: Company[] = []
  for (const id of new Set(listed.map(item => item.group))) {
    const company = companyOf(providers, id)
    if (company.subscription || company.program || company.keys.length) out.push(company)
  }
  return out
}

function judgesOf(providers: AccountProvider[]) {
  return providers.filter(item => item.judge_only && !item.id.startsWith('custom:') && !item.id.startsWith('acp:') && !item.by_address)
}

/** The part of a provider's name that a person uses, and the word in brackets that tells it apart. */
function judgeName(name: string) {
  const match = /\s*\(([^)]*)\)\s*$/.exec(name)
  return match ? {left: name.slice(0, match.index), right: match[1]} : {left: name, right: ''}
}

/** The name of an official program, with a small mark ahead of it when this PC lacks it. */
function programName(p: AccountProvider): ReactNode {
  return <>{p.install && <span className="provider-needs">{say('설치 필요')}</span>}{p.install && ' '}{p.name}</>
}

type Props = {initial:AddStep; login?:AccountLogin; version:number; refresh:()=>void; providers:AccountProvider[]; close:()=>void; registered:()=>void}

export function AccountDialog({initial,providers,close,registered,login,version,refresh}:Props) {
  const [step,setStep] = useState(initial)
  const [history,setHistory] = useState<AddStep[]>([])
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const secret = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null)
  const calledOff = useRef(false)
  const customPage = step.page === 'custom-api' || step.page === 'custom-acp'
  const custom = useRead<{custom_providers:CustomEndpoint[]}>(customPage ? customProvidersPath : '', version)
  // The key or JSON field takes focus when its page shows. This runs after the dialog has opened and noted its opener;
  // autoFocus would focus the field first and leave the field as the opener focus returns to.
  useEffect(() => { secret.current?.focus() }, [step.page])
  const companies = companiesOf(providers), judges = judgesOf(providers)
  const company = step.page === 'group' || step.page === 'keypick' ? companyOf(providers, step.group) : undefined
  const customEndpoints = providers.filter(item => item.id.startsWith('custom:') && !item.by_address)
  const p = providers.find(item => item.id === step.provider)
  const install = step.page === 'cli' && p ? p.install : undefined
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
  async function copy(command: string) {
    try {await copyWords(command); toast(say('복사했습니다'))}
    catch (e) {toastFailure(new Error(say('클립보드에 복사할 수 없음 · {error}', {error: errorText(e)})))}
  }
  async function save() {
    const field = secret.current
    if (p && step.page==='cli') {
      setBusy(true); setError(''); calledOff.current = false
      try {
        if (p.install) {
          const answer = await request<{installed:boolean}>('/api/accounts/check-install',{provider:p.id})
          if (!answer.installed) setError(say('아직 찾지 못했습니다. 설치가 끝났으면 Theora를 다시 시작하세요.'))
          else refresh()
        } else {
          await request('/api/accounts',{provider:p.id})
          registered()
        }
      } catch (e) {if (!calledOff.current) setError(errorText(e))} finally {setBusy(false)}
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
  // An address is of no use without its account, so neither stays when the other does not come.
  async function saveCustom(form: HTMLFormElement) {
    const list = custom?.data?.custom_providers
    if (!list) return
    const entry = customEndpointFromForm(form, step.page === 'custom-acp'), key = form.querySelector<HTMLInputElement>('[name=key]')
    if (list.some(other => other.id === entry.id)) {setError(say('{name}은 이미 쓰는 이름입니다', {name: ownName(entry.id)})); return}
    const write = (custom_providers: CustomEndpoint[]) => request(customProvidersPath,{custom_providers},undefined,'PUT')
    setBusy(true); setError('')
    try {
      await write([...list, entry])
      if (key) await request('/api/accounts',{provider:entry.id,key:key.value.trim()}).catch(async e => {
        await write(list).catch(left => {throw new Error(errorText(e)+' · '+errorText(left))})
        throw e
      })
      registered()
    } catch (e) {setError(errorText(e)); refresh()}
    finally {setBusy(false)}
  }
  // The program waits for the person, who may not come back from its page.
  const waiting = busy && step.page === 'cli' && !install
  const printed = waiting && login?.provider === step.provider && login.url ? login : undefined
  const callOff = () => {calledOff.current = true; void dismissAccountLogin().catch(e => setError(errorText(e)))}
  function dismiss() {if (waiting) callOff(); else if (!busy) close()}
  if (step.page === 'browser' || step.page === 'device') return <SubscriptionLogin id={step.provider} provider={p}
    device={step.page === 'device'} existing={login} version={version} close={close} refresh={refresh}/>
  const title = step.page === 'providers' ? say('계정 추가')
    : step.page === 'judge' ? say('허락 판단 전용')
    : step.page === 'group' ? (step.group === 'custom' ? say('사용자 지정') : company?.name || say('연결 방식'))
    : step.page === 'keypick' ? say('{name} API 키', {name: company?.name ?? ''})
    : step.page === 'custom-api' ? say('API 주소로 연결')
    : step.page === 'custom-acp' ? say('다른 프로그램 연결')
    : step.page === 'subscription' ? say('{name} · 직접 연결', {name: subscriptionName(step.provider)})
    : step.page === 'cli' ? (install ? say('{name} 설치', {name: p?.name ?? ''}) : say('{name} 로그인', {name: p?.name ?? step.provider}))
    : ownName(p?.name ?? step.provider ?? '')+' '+(step.page === 'service' ? say('서비스 계정') : say('API 키'))
  const secretPage = step.page === 'key' || step.page === 'service'
  const hasBack = history.length > 0
  return <SettingsDialog title={title} close={dismiss} footer={<>
    {waiting ? <button className="s-text" onClick={callOff}>{say('로그인 취소')}</button>
      : hasBack ? <button className="s-text" disabled={busy} onClick={back}>{say('뒤로')}</button>
      : <button className="s-text" onClick={dismiss} disabled={busy}>{say('취소')}</button>}
    {step.page === 'cli' && p && (install
      ? <button className="s-text primary" onClick={save} disabled={busy}>{say('다시 확인')}</button>
      : printed ? <Link className="s-text primary" to={{kind:'web',address:printed.url!}}>{say('로그인 페이지 열기')}</Link>
      : <button className="s-text primary" onClick={save} disabled={busy}>{busy ? say('로그인 중…') : say('로그인')}</button>)}
    {secretPage && <button className="s-text primary" onClick={save} disabled={busy}>{say('저장')}</button>}
    {customPage && <button className="s-text primary" type="submit" form="custom-provider" disabled={busy || !custom?.data}>{busy ? say('연결하는 중…') : say('연결')}</button>}
  </>}>
    {step.page === 'providers' && <div className="provider-list">
      {companies.map(c => <button key={c.id} className="provider-pick" onClick={() => forward({page:'group', group:c.id})}>
        <b>{c.name}</b>{c.hint && <span className="provider-pick-side">{c.hint}</span>}<Icon name="chev"/>
      </button>)}
      <hr/>
      {judges.length > 0 && <button className="provider-pick" onClick={() => forward({page:'judge'})}>
        <b>{say('허락 판단 전용')}</b><Icon name="chev"/>
      </button>}
      <button className="provider-pick" onClick={() => forward({page:'group', group:'custom'})}>
        <b>{say('사용자 지정')}</b><Icon name="chev"/>
      </button>
    </div>}
    {step.page === 'group' && step.group === 'custom' && <div className="provider-list">
      <button className="provider-pick" onClick={() => forward({page:'custom-api'})}>
        <b>{say('API 주소')}</b><span className="provider-pick-side">{say('LM Studio 등')}</span><Icon name="chev"/>
      </button>
      <button className="provider-pick" onClick={() => forward({page:'custom-acp'})}>
        <b>{say('다른 프로그램')}</b><span className="provider-pick-side">{say('opencode 등')}</span><Icon name="chev"/>
      </button>
      {customEndpoints.map(item => <button key={item.id} className="provider-pick" onClick={() => forward({page:'key', provider:item.id})}>
        <b>{ownName(item.id)}</b><span className="provider-pick-side">{say('키 추가')}</span><Icon name="chev"/>
      </button>)}
    </div>}
    {step.page === 'group' && step.group !== 'custom' && company && <div className="provider-list">
      {company.subscription && <button className="provider-pick" onClick={() => forward({page:'subscription', provider:company.subscription!.id})}>
        <b>{say('구독 · 직접 연결')}</b><span className="provider-pick-side">{company.hint}</span><Icon name="chev"/>
      </button>}
      {company.program && <button className="provider-pick" onClick={() => forward({page:'cli', provider:company.program!.id})}>
        <b>{say('구독 · 공식 프로그램')}</b><span className="provider-pick-side">{programName(company.program)}</span><Icon name="chev"/>
      </button>}
      {company.keys.length > 0 && <button className="provider-pick" onClick={() => forward(company.keys.length === 1
        ? {page:company.keys[0].service_account ? 'service' : 'key', provider:company.keys[0].id} : {page:'keypick', group:company.id})}>
        <b>{say('API 키')}</b>{company.keys.length > 1 && <span className="provider-pick-side">{company.keys.map(k => k.name).join(', ')}</span>}<Icon name="chev"/>
      </button>}
    </div>}
    {step.page === 'keypick' && company && <div className="provider-list">{company.keys.map(k =>
      <button key={k.id} className="provider-pick" onClick={() => forward({page:k.service_account ? 'service' : 'key', provider:k.id})}>
        <b>{k.name}</b>{k.service_account && <span className="provider-pick-side">{say('서비스 계정')}</span>}<Icon name="chev"/>
      </button>)}</div>}
    {step.page === 'judge' && <>
      <p className="s-note">{say('명령이나 도구를 써도 되는지 판단할 때만 쓰는 모델입니다. 대화에는 쓰지 않습니다.')}</p>
      <div className="provider-list">{judges.map(item => {
        const {left, right} = judgeName(item.name)
        return <button key={item.id} className="provider-pick" onClick={() => forward({page:item.service_account ? 'service' : 'key', provider:item.id})}>
          <b>{left}</b>{right && <span className="provider-pick-side">{right}</span>}<Icon name="chev"/>
        </button>
      })}</div>
    </>}
    {step.page === 'subscription' && <>
      <p className="s-note">{step.provider === 'codex'
        ? say('브라우저에서 ChatGPT에 로그인합니다. 설치할 것은 없습니다.')
        : say('브라우저에서 Claude에 로그인합니다. 설치할 것은 없습니다.')}</p>
      <p className="s-note">{step.provider === 'codex'
        ? say('OpenAI가 공식으로 지원하는 연결은 아니어서 서비스가 바뀌면 멈출 수 있습니다.')
        : say('Anthropic이 공식으로 지원하는 연결은 아니어서 서비스가 바뀌면 멈출 수 있습니다.')}</p>
      {step.provider === 'claude' && <p className="s-note">{say('요청에 Claude Code의 버전과 식별 정보를 씁니다.')}</p>}
      <div className="s-row">
        <button className="s-text primary" onClick={() => forward({page:'browser',provider:step.provider})}>{say('브라우저 로그인')}</button>
        {step.provider === 'codex' && <button className="s-text" onClick={() => forward({page:'device',provider:step.provider})}>{say('기기 코드 로그인')}</button>}
      </div>
    </>}
    {step.page === 'cli' && p && (install ? <>
      <p className="s-note">{say('이 PC에 {name}가 없습니다.', {name: p.name})}</p>
      <ol className="install-steps">
        <li>{install.windows ? say('시작 메뉴에서 PowerShell을 찾아 엽니다') : say('터미널을 엽니다')}</li>
        <li>{say('아래 명령을 붙여 넣고 Enter를 누릅니다')}
          <div className="install-command"><code>{install.command}</code>
            <button type="button" className="s-text" onClick={() => void copy(install.command)}>{say('복사')}</button></div></li>
        <li>{say('끝나면 ‘다시 확인’을 누릅니다')}</li>
      </ol>
      <p className="s-note"><Link className="install-docs" to={{kind:'web',address:install.docs}}>{say('공식 설치 안내')}</Link></p>
    </> : printed ? <>
      <p className="s-note">{say('로그인 페이지를 열고, 거기 보이는 코드가 아래와 같으면 승인하세요.')}</p>
      <div className="account-state"><i className="dot warn"/>{say('로그인을 기다리는 중')}{' '}<code>{printed.code}</code></div>
    </> : <>
      <p className="s-note">{p.id === 'muse-cli' ? say('이 PC에 설치된 {name}에서 로그인합니다. 로그인을 누르면 로그인 페이지와 확인 코드가 나옵니다.', {name: p.name})
        : say('이 PC에 설치된 {name}에서 로그인합니다. 브라우저가 열리면 로그인을 마치세요.', {name: p.name})}</p>
      <p className="s-note">{p.id !== 'muse-cli' && say('브라우저가 열리지 않으면 터미널에서 theora login {id} 명령을 실행하세요.', {id: p.id}) + ' '}{p.multi_account ? say('로그인마다 별도 계정을 추가합니다. 계정 순서대로 시도합니다.') : say('단일 계정만 지원합니다.')}</p>
      {p.id === 'muse-cli' && <p className="s-note">{say('구독이 있으면 구독 한도를 쓰고, 없으면 쓴 만큼 요금이 나올 수 있습니다. 시험 지원 중인 연결입니다.')}</p>}
    </>)}
    {step.page === 'custom-acp' && <p className="s-note">{say('다른 앱에서 불러 쓰는 기능(ACP)이 있는 프로그램만 됩니다.')}</p>}
    {p?.optional_key && <p className="s-note">{say('인증이 필요 없는 서버는 API 키를 비워 두고 저장하세요.')}</p>}
    {step.page === 'service' && <label className="s-field">{say('서비스 계정 JSON')}<textarea ref={node => {secret.current=node}} spellCheck={false} autoComplete="off"/></label>}
    {step.page === 'key' && <label className="s-field">{say('API 키')}<input type="password" ref={node => {secret.current=node}} autoComplete="off" onKeyDown={e => {if (e.key === 'Enter' && !busy) void save()}}/></label>}
    {customPage && <form id="custom-provider" onSubmit={e => {e.preventDefault(); void saveCustom(e.currentTarget)}}>
      <CustomProviderFields acp={step.page === 'custom-acp'}/>
    </form>}
    {(error || (customPage && custom?.error)) && <p className="banner err" role="alert">{error || custom?.error}</p>}
  </SettingsDialog>
}
