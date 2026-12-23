import { useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { errorText, request } from './api'
import { byteSize } from './detail'
import type { Mode } from './theme'
import { useRead } from './useRead'
import './settings.css'
import { DesktopSettings } from './Desktop'
import { language, locale, say, sayWith } from './text'

interface ArchiveItem {
  id: string; title: string; project: string; kind: 'task' | 'conversation'; size: number; archived_at: string
}

const day = new Intl.DateTimeFormat(locale, {month: 'long', day: 'numeric'})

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

/** What the person chose for the screens, the same on every device. */
export interface ConsoleSettings { language: string; languages: {id: string; name: string}[] }

/** The screen, and the archives with when each goes; checked ones are deleted after a confirmation. */
export function GeneralSettings({settings, saved, mode, setMode, version, refresh}: {settings: ReturnType<typeof useRead<ConsoleSettings>>; saved: () => void; mode: Mode; setMode: (m: Mode) => void; version: number; refresh: () => void}) {
  const sandbox = useRead<{idle_seconds: number}>('/api/sandbox/settings', version)
  const result = useRead<{items: ArchiveItem[]; days: number}>('/api/archives', version)
  const [saveError, setSaveError] = useState('')
  async function save(change: Partial<ConsoleSettings>) {
    setSaveError('')
    try { await request('/api/settings/console', change, undefined, 'PUT'); saved() }
    catch (err) { setSaveError(errorText(err)) }
  }
  const [picked, setPicked] = useState<string[]>([])
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const items = result?.data?.items || []
  const days = result?.data?.days || 0
  const ids = items.filter(item => picked.includes(item.id)).map(item => item.id)
  async function remove() {
    setBusy(true)
    setError('')
    try {
      await request('/api/archives/delete', {ids})
      setPicked([])
      setConfirm(false)
    } catch (err) { setError(errorText(err)); setConfirm(false) }
    finally { setBusy(false); refresh() }
  }
  const gone = (at: string) => {
    const date = new Date(at)
    date.setDate(date.getDate() + days)
    return say('{date} 지움', {date: day.format(date)})
  }
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('화면')}</h2></div>
      {(settings?.error || saveError) && <p role="alert" className="banner err">{settings?.error || saveError}</p>}
      <div className="s-row">{say('화면 모드')}<div className="s-seg s-end" role="group" aria-label={say('화면 모드')}>
        {(['light', 'dark', 'system'] as const).map((value, i) => <button key={value} aria-pressed={mode === value}
          onClick={() => setMode(value)}>{[say('라이트'), say('다크'), say('시스템')][i]}</button>)}</div></div>
      {settings?.data && <div className="s-row">{say('언어')}<div className="s-seg s-end" role="group" aria-label={say('언어')}>
        {settings.data.languages.map(l => <button key={l.id} aria-pressed={language === l.id} onClick={() => save({language: l.id})}>{l.name}</button>)}</div></div>}
    </section>
    <DesktopSettings/>
    <section className="s-group"><div className="s-head"><h2>{say('대화 샌드박스')}</h2></div>
      {sandbox?.error && <p role="alert" className="banner err">{sandbox.error}</p>}
      {sandbox?.data && <SandboxIdle key={sandbox.data.idle_seconds} seconds={sandbox.data.idle_seconds} refresh={refresh}/>}
    </section>
    <section className="s-group" aria-labelledby="archives-heading">
      <div className="s-head" id="archives-heading"><h2>{say('보관')}</h2>{result?.data && <small>{say('{n}건', {n: items.length})}</small>}
        <span className="s-end"><button className="s-text danger" disabled={!ids.length} onClick={() => setConfirm(true)}>{ids.length ? say('선택한 {n}건 지우기', {n: ids.length}) : say('골라서 지우기')}</button></span></div>
      {result?.error && <p role="alert" className="banner err">{result.error}</p>}
      {error && <p role="alert" className="banner err">{error}</p>}
      {result?.data && <RetentionDays key={days} days={days} save={async next => {
        setError('')
        try { await request('/api/archives/settings', {days: next}, undefined, 'PUT'); refresh() }
        catch (err) { setError(errorText(err)) }
      }}/>}
      {items.length > 0 && <label className="s-row archive-row archive-all"><input type="checkbox" aria-label={say('보관본 모두 고르기')}
        checked={ids.length === items.length} onChange={e => setPicked(e.target.checked ? items.map(item => item.id) : [])}/>
        <span>{say('모두 고르기')}</span><small className="archive-size">{byteSize(items.reduce((n, item) => n + item.size, 0))}</small><span/></label>}
      {items.map(item => <label className="s-row archive-row" key={item.id}>
        <input type="checkbox" checked={picked.includes(item.id)}
          onChange={e => setPicked(e.target.checked ? [...picked, item.id] : picked.filter(id => id !== item.id))}/>
        <span className="archive-name"><b>{item.title || item.id}</b><small>{item.kind === 'task' ? 'Task' : say('대화')} · {item.id} · {item.project.split(/[\\/]/).pop()}</small></span>
        <small className="archive-size">{byteSize(item.size)}</small>
        <small className="archive-when">{days > 0 && gone(item.archived_at)}</small>
      </label>)}
    </section>
    <AlertDialog width={420} isOpen={confirm} onOpenChange={open => {if (!open && !busy) setConfirm(false)}}
      title={say('선택한 {n}건을 지울까요?', {n: ids.length})} description={say('지운 보관본은 되살릴 수 없습니다.')}
      cancelLabel={say('취소')} actionLabel={say('지우기')} isActionLoading={busy} onAction={remove}/>
  </>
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
