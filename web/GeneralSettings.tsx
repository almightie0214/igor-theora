import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { keyName } from './actions'
import { LiveMarkdown } from './Markdown'
import { usePreferences, workLevels, type Preferences } from './preferences'
import { useRead } from './useRead'
import './settings.css'
import { DesktopSettings } from './Desktop'
import { language, say, sayWith } from './text'

function RetentionDays({days, save}: {days: number; save: (days: number) => Promise<void>}) {
  const [enabled, setEnabled] = useState(days > 0)
  const [value, setValue] = useState(String(days || 30))
  const [busy, setBusy] = useState(false)
  const next = enabled ? Number(value) : 0
  return <form className="s-row archive-days" onSubmit={async e => {
    e.preventDefault()
    setBusy(true)
    try { await save(next) } finally { setBusy(false) }
  }}>
    <label className="archive-auto">{say('자동 정리')}<input type="checkbox" aria-label={say('자동 정리')} checked={enabled} disabled={busy}
      onChange={e => setEnabled(e.target.checked)}/></label>
    {enabled && <label className="s-muted">{sayWith('보관 후 {days}일 뒤 지움', {days: <input type="number" aria-label={say('보관 일수')} min="1" step="1" required
      value={value} disabled={busy} onChange={e => setValue(e.target.value)}/>})}</label>}
    {next !== days && <button className="s-text" disabled={busy}>{say('저장')}</button>}
  </form>
}

/** The screen, the conversations, and what is put away or deleted by itself. */
export function GeneralSettings({version, refresh}: {version: number; refresh: () => void}) {
  const preferences = usePreferences()
  const sandbox = useRead<{idle_seconds: number}>('/api/sandbox/settings', version)
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('화면')}</h2></div>
      {preferences.error && <p role="alert" className="banner err">{preferences.error}</p>}
      <div className="s-row">{say('화면 모드')}<div className="s-seg s-end" role="group" aria-label={say('화면 모드')}>
        {(['light', 'dark', 'system'] as const).map((value, i) => <button key={value} aria-pressed={preferences.theme === value}
          onClick={() => preferences.save({theme: value})}>{[say('라이트'), say('다크'), say('시스템')][i]}</button>)}</div></div>
      {!!preferences.languages.length && <div className="s-row">{say('언어')}<div className="s-seg s-end" role="group" aria-label={say('언어')}>
        {preferences.languages.map(l => <button key={l.id} aria-pressed={language === l.id} onClick={() => preferences.save({language: l.id})}>{l.name}</button>)}</div></div>}
    </section>
    <ChatSettings/>
    <DesktopSettings/>
    <section className="s-group"><div className="s-head"><h2>{say('대화 샌드박스')}</h2></div>
      {sandbox?.error && <p role="alert" className="banner err">{sandbox.error}</p>}
      {sandbox?.data && <SandboxIdle key={sandbox.data.idle_seconds} seconds={sandbox.data.idle_seconds} refresh={refresh}/>}
    </section>
    <Cleanup version={version} refresh={refresh}/>
  </>
}

function Cleanup({version, refresh}: {version: number; refresh: () => void}) {
  const {archive_after, save} = usePreferences()
  const archives = useRead<{days: number}>('/api/archives', version)
  const [error, setError] = useState('')
  const days = archives?.data?.days
  return <section className="s-group"><div className="s-head"><h2>{say('정리#묶음')}</h2></div>
    <div className="s-row">{say('열지 않은 대화 보관')}<div className="s-seg s-end" role="group" aria-label={say('열지 않은 대화 보관')}>
      {([0, 7, 14, 30] as const).map(n => <button key={n} aria-pressed={archive_after === n} onClick={() => save({archive_after: n})}>{n ? say('{n}일', {n}) : say('안 함')}</button>)}</div></div>
    {(error || archives?.error) && <p role="alert" className="banner err">{error || archives?.error}</p>}
    {days !== undefined && <RetentionDays key={days} days={days} save={async next => {
      setError('')
      try { await request('/api/archives/settings', {days: next}, undefined, 'PUT'); refresh() }
      catch (err) { setError(errorText(err)) }
    }}/>}
  </section>
}

const sample = say('이렇게 **나타납니다**. 문장이 끝날 때까지 `기호`가 번쩍이지 않습니다.') + '\n\n' + say('다음 문단은 이어서 나옵니다.')
/** Writes a short answer the way the choices above make it. */
function AnswerPreview() {
  const [text, setText] = useState('')
  useEffect(() => setText(sample), [])
  return <div className="answer-preview" aria-hidden="true"><LiveMarkdown text={text}/></div>
}

function ChatSettings() {
  const {send, work, think, reveal, smooth, wrap, save} = usePreferences()
  const choice = <K extends 'send' | 'work' | 'think' | 'reveal'>(name: string, key: K, value: Preferences[K], choices: [Preferences[K], string][]) =>
    <div className="s-row">{name}<div className="s-seg s-end" role="group" aria-label={name}>{choices.map(([id, label]) =>
      <button key={id} aria-pressed={value === id} onClick={() => save({[key]: id})}>{label}</button>)}</div></div>
  const check = (name: string, on: boolean, change: (on: boolean) => void) => <label className="s-row"><span>{name}</span>
    <input className="s-end" type="checkbox" checked={on} onChange={e => change(e.target.checked)}/></label>
  return <section className="s-group"><div className="s-head"><h2>{say('대화')}</h2></div>
    {choice(say('보내기'), 'send', send, [['enter', keyName('Enter')], ['ctrl-enter', keyName('Ctrl+Enter')]])}
    {choice(say('작업 과정'), 'work', work, workLevels)}
    {choice(say('생각'), 'think', think, [['hide', say('숨기기')], ['fold', say('접기')], ['open', say('펴기')]])}
    {choice(say('답이 나타나는 단위'), 'reveal', reveal, [['letter', say('글자')], ['word', say('낱말')], ['paragraph', say('문단')]])}
    {check(say('부드럽게 떠오르기'), smooth, smooth => void save({smooth}))}
    {check(say('코드 줄바꿈'), wrap, wrap => void save({wrap}))}
    <AnswerPreview key={reveal + smooth}/>
  </section>
}

function SandboxIdle({seconds, refresh}: {seconds: number; refresh: () => void}) {
  const [value, setValue] = useState(String(seconds))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  return <form className="s-row archive-days" onSubmit={async e => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try { await request('/api/sandbox/settings', {idle_seconds: Number(value)}, undefined, 'PUT'); refresh() }
    catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }}>
    {say('마지막 명령 후 닫기')}<label className="s-end"><input type="number" required min="1" step="1" aria-label={say('샌드박스 대기 시간(초)')}
      value={value} disabled={busy} onChange={e => setValue(e.target.value)}/>{say('초')}</label>
    {Number(value) > 0 && Number(value) % 60 === 0 && <small>{say('{value}분', {value: Number(value) / 60})}</small>}
    {Number(value) !== seconds && <button className="s-text" disabled={busy}>{say('저장')}</button>}
    {error && <span role="alert">{error}</span>}
  </form>
}
