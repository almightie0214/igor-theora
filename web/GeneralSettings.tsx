import { useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { errorText, request } from './api'
import { byteSize } from './detail'
import type { Mode } from './theme'
import { useRead } from './useRead'
import './settings.css'
import { DesktopSettings } from './Desktop'

interface ArchiveItem {
  id: string; title: string; project: string; kind: 'task' | 'conversation'; size: number; archived_at: string
}

const day = new Intl.DateTimeFormat('ko-KR', {month: 'long', day: 'numeric'})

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
    <label className="archive-auto">자동 정리<input type="checkbox" aria-label="자동 정리" checked={enabled} disabled={busy}
      onChange={e => setEnabled(e.target.checked)}/></label>
    {enabled && <label className="s-muted">보관 후 <input type="number" aria-label="보관 일수" min="1" step="1" required
      value={value} disabled={busy} onChange={e => setValue(e.target.value)}/>일 뒤 지움</label>}
    {next !== days && <button className="s-text" disabled={busy}>저장</button>}
  </form>
}

/** Theme, and the archives with when each goes; checked ones are deleted after a confirmation. */
export function GeneralSettings({mode, setMode, version, refresh}: {mode: Mode; setMode: (m: Mode) => void; version: number; refresh: () => void}) {
  const sandbox = useRead<{idle_seconds: number}>('/api/sandbox/settings', version)
  const result = useRead<{items: ArchiveItem[]; days: number}>('/api/archives', version)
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
    return day.format(date) + ' 지움'
  }
  return <>
    <section className="s-group"><div className="s-head"><h2>테마</h2></div>
      <div className="s-row">화면 모드<div className="s-seg s-end" role="group" aria-label="테마">
        {(['light', 'dark', 'system'] as const).map((value, i) => <button key={value} aria-pressed={mode === value}
          onClick={() => setMode(value)}>{['라이트', '다크', '시스템'][i]}</button>)}</div></div>
    </section>
    <DesktopSettings/>
    <section className="s-group"><div className="s-head"><h2>대화 샌드박스</h2></div>
      {sandbox?.error && <p role="alert" className="banner err">{sandbox.error}</p>}
      {sandbox?.data && <SandboxIdle key={sandbox.data.idle_seconds} seconds={sandbox.data.idle_seconds} refresh={refresh}/>}
    </section>
    <section className="s-group" aria-labelledby="archives-heading">
      <div className="s-head" id="archives-heading"><h2>보관</h2>{result?.data && <small>{items.length}건</small>}
        <span className="s-end"><button className="s-text danger" disabled={!ids.length} onClick={() => setConfirm(true)}>{ids.length ? '선택한 '+ids.length+'건 지우기' : '골라서 지우기'}</button></span></div>
      {result?.error && <p role="alert" className="banner err">{result.error}</p>}
      {error && <p role="alert" className="banner err">{error}</p>}
      {result?.data && <RetentionDays key={days} days={days} save={async next => {
        setError('')
        try { await request('/api/archives/settings', {days: next}, undefined, 'PUT'); refresh() }
        catch (err) { setError(errorText(err)) }
      }}/>}
      {items.length > 0 && <label className="s-row archive-row archive-all"><input type="checkbox" aria-label="보관본 모두 고르기"
        checked={ids.length === items.length} onChange={e => setPicked(e.target.checked ? items.map(item => item.id) : [])}/>
        <span>모두 고르기</span><small className="archive-size">{byteSize(items.reduce((n, item) => n + item.size, 0))}</small><span/></label>}
      {items.map(item => <label className="s-row archive-row" key={item.id}>
        <input type="checkbox" checked={picked.includes(item.id)}
          onChange={e => setPicked(e.target.checked ? [...picked, item.id] : picked.filter(id => id !== item.id))}/>
        <span className="archive-name"><b>{item.title || item.id}</b><small>{item.kind === 'task' ? 'Task' : '대화'} · {item.id} · {item.project.split(/[\\/]/).pop()}</small></span>
        <small className="archive-size">{byteSize(item.size)}</small>
        <small className="archive-when">{days > 0 && gone(item.archived_at)}</small>
      </label>)}
    </section>
    <AlertDialog width={420} isOpen={confirm} onOpenChange={open => {if (!open && !busy) setConfirm(false)}}
      title={'선택한 ' + ids.length + '건을 지울까요?'} description="지운 보관본은 되살릴 수 없습니다."
      cancelLabel="취소" actionLabel="지우기" isActionLoading={busy} onAction={remove}/>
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
    마지막 명령 후 닫기<label className="s-end"><input type="number" required min="1" step="1" aria-label="샌드박스 대기 시간(초)"
      value={value} disabled={busy} onChange={e => setValue(e.target.value)}/>초</label>
    {Number(value) > 0 && Number(value) % 60 === 0 && <small>{Number(value) / 60}분</small>}
    {Number(value) !== seconds && <button className="s-text" disabled={busy}>저장</button>}
    {error && <span role="alert">{error}</span>}
  </form>
}
