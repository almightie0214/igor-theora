import { Fragment, useEffect, useRef, useState } from 'react'
import { accountName, errorText, request, type Account, type AccountProvider } from './api'
import { act, useActions } from './actions'
import { Icon, IconButton } from './icons'
import { hidden } from './look'
import { QuotaBars, useNow } from './Quota'
import { sections, type Section } from './route'
import { say } from './text'
import { problemLines, type Problems } from './Problems'
import { toast } from './Toast'

const sectionIcons: Record<Section, Parameters<typeof Icon>[0]['name']> = {screen:'sliders', alerts:'bell', accounts:'user', models:'cube', permissions:'shield', memory:'book', tools:'plug', app:'progress', storage:'archive', tokens:'chart'}

/** The quota panel shares the settings menu's lifetime but scrolls independently. */
export function QuotaMenu({accounts, providers, problems: found, navigate}: {accounts: Account[]; providers: AccountProvider[]; problems?: Problems; navigate: (path: string) => void}) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const now = useNow()
  const [checking, setChecking] = useState(false)
  const [failure, setFailure] = useState('')
  const [failures, setFailures] = useState<Record<string, string>>({})
  useActions({recheck: !checking && (() => void recheck().then(done => {if (done) toast(say('한도를 다시 조회했습니다')); else setOpen(true)}))})
  // The new limits arrive through the settings event the server sends after asking the providers.
  async function recheck() {
    setChecking(true); setFailure('')
    try {
      const errors = (await request<{errors: Record<string, string>}>('/api/accounts/refresh', {})).errors || {}
      setFailures(errors)
      return !Object.keys(errors).length
    } catch (e) { setFailure(errorText(e)); return false }
    finally { setChecking(false) }
  }
  useEffect(() => {
    if (!open) return
    menu.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus()
    function outside(e: PointerEvent) { if (!button.current?.parentElement?.contains(e.target as Node)) setOpen(false) }
    function key(e: KeyboardEvent) { if (e.key === 'Escape') { e.stopPropagation(); setOpen(false); button.current?.focus() } }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', key, true)
    return () => { document.removeEventListener('pointerdown', outside); document.removeEventListener('keydown', key, true) }
  }, [open])
  const limited = accounts.flatMap(a => {
    const windows = a.logged_in && !a.auth_error ? (a.windows || []).filter(w => w.remaining_percent !== null) : []
    return windows.length ? [{a, windows, left: Math.min(...windows.map(w => w.remaining_percent!))}] : []
  })
  const names = Object.fromEntries(providers.map(p => [p.id, p.name]))
  const groups = [...new Set(limited.map(q => q.a.provider))]
  // The button marks only what a person must fix; a spent limit needs nothing, as roles move to their next model.
  const mend = problemLines(found)
  const problems = [...mend.map(([told]) => told), ...accounts.flatMap(a => a.auth_error ? [a.provider.startsWith('acp:') ? hidden(accountName(a)) + ' ' + say('연결 실패') : say('{name} 인증 파일 오류', {name: hidden(accountName(a))})] : !a.logged_in ? [say('{name} 로그인 없음', {name: names[a.provider] || a.provider})] : [])]
  return <div className="quota-menu">
    <button ref={button} className="srow quota" aria-haspopup="menu" aria-expanded={open} title={problems.join(' · ') || say('설정')} onClick={() => setOpen(!open)}>
      <Icon name="gear"/>{say('설정')}
      {!!problems.length && <Icon name="alert" className="quota-alert"/>}
    </button>
    {open && <div ref={menu} className="menu-pop">
      <div role="menu" aria-label={say('설정')}>
        {mend.map(([told, section]) => <button key={told} className="item mend" role="menuitem" onClick={() => { setOpen(false); button.current?.focus(); navigate('/settings/' + section) }}><Icon name="alert"/><span>{told}</span></button>)}
        {Object.entries(sections).map(([id, label]) => <button key={id} className="item" role="menuitem" onClick={() => {
          setOpen(false)
          button.current?.focus()
          navigate('/settings/' + id)
        }}><Icon name={sectionIcons[id as Section]}/>{label}</button>)}
        <button className="item" role="menuitem" onClick={() => {setOpen(false); button.current?.focus(); act('keys')}}><Icon name="help"/>{say('도움말')}</button>
      </div>
      {!!groups.length && <section className="quota-panel" aria-label={say('사용량')} tabIndex={0}>
        <h3>{say('사용량')}<IconButton name="refresh" className={checking ? 'spin' : ''} label={say('한도 다시 조회')} disabled={checking} onClick={() => void recheck()}/></h3>
        {failure && <p className="quota-error" role="alert">{failure}</p>}
        {groups.map(p => <Fragment key={p}><h4>{names[p] || p}</h4>{limited.filter(q => q.a.provider === p).map(q =>
          <div className="acct" key={q.a.account}><div className="acct-name"><span className="priv">{accountName(q.a)}</span></div><QuotaBars windows={q.windows} now={now} short/>
            {failures[q.a.account] && <p className="quota-error" role="alert">{failures[q.a.account]}</p>}</div>)}</Fragment>)}
      </section>}
    </div>}
  </div>
}
