import { useState } from 'react'
import { errorText, request } from './api'
import { byteSize } from './detail'
import { Modal } from './Modal'
import { useRead } from './useRead'
import './settings.css'

interface ArchiveItem {
  id: string; title: string; project: string; kind: 'task' | 'conversation'; size: number
}

function RetentionDays({days, save}: {days: number; save: (days: number) => Promise<void>}) {
  const [enabled, setEnabled] = useState(days > 0)
  const [value, setValue] = useState(String(days || 30))
  const [busy, setBusy] = useState(false)
  const next = enabled ? Number(value) : 0
  return <form className="archive-days" onSubmit={async e => {
    e.preventDefault()
    setBusy(true)
    try { await save(next) } finally { setBusy(false) }
  }}>
    <label><input type="checkbox" aria-label="자동 정리" checked={enabled} disabled={busy}
      onChange={e => setEnabled(e.target.checked)}/> 자동 정리</label>
    {enabled && <label>보관 후 <input type="number" aria-label="보관 일수" min="1" step="1" required
      value={value} disabled={busy} onChange={e => setValue(e.target.value)}/>일 뒤 지우기</label>}
    {next !== days && <button className="btn" disabled={busy}>저장</button>}
  </form>
}

export function ArchiveSettings({version, refresh}: {version: number; refresh: () => void}) {
  const result = useRead<{items: ArchiveItem[]; days: number}>('/api/archives', version)
  const [choice, setChoice] = useState<'some' | 'all'>()
  const [selected, setSelected] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const items = result?.data?.items || []
  const size = items.reduce((n, item) => n + item.size, 0)
  const ids = items.filter(item => selected.includes(item.id)).map(item => item.id)
  const count = choice === 'all' ? items.length : ids.length
  function choose(mode: 'some' | 'all') {
    setSelected([])
    setChoice(mode)
    setError('')
  }
  async function remove() {
    setBusy(true)
    setError('')
    try {
      await request('/api/archives/delete', choice === 'all' ? {all: true} : {ids})
      setChoice(undefined)
    } catch (err) { setError(errorText(err)) }
    finally { setBusy(false); refresh() }
  }
  return <div className="col settings-page">
    {result?.error && <p role="alert" className="banner err">{result.error}</p>}
    {result?.data && <>
      {items.length > 0 && <section className="archive-controls">
        <span>{items.length}건 · {byteSize(size)}</span>
        <button className="btn" onClick={() => choose('some')}>골라 지우기</button>
        <button className="btn" onClick={() => choose('all')}>모두 지우기</button>
      </section>}
      <RetentionDays key={result.data.days} days={result.data.days} save={async days => {
        setError('')
        try { await request('/api/archives/settings', {days}, undefined, 'PUT'); refresh() }
        catch (err) { setError(errorText(err)) }
      }}/>
    </>}
    {!choice && error && <p className="banner err" role="alert">{error}</p>}
    {choice && <Modal title={choice === 'all' ? '모든 보관본을 지울까요?' : '지울 보관본 선택'} close={() => {if (!busy) setChoice(undefined)}}>
      {choice === 'some' && <div className="archive-choices">{items.map(item =>
        <label key={item.id}><input type="checkbox" checked={selected.includes(item.id)} disabled={busy}
          onChange={e => setSelected(e.target.checked ? [...selected, item.id] : selected.filter(id => id !== item.id))}/>
          <span>{item.title || item.id}<small>{item.kind === 'task' ? 'Task' : '대화'} · {item.id} · {item.project} · {byteSize(item.size)}</small></span>
        </label>)}</div>}
      <p className="settings-note">지운 보관본은 되살릴 수 없습니다.</p>
      {error && <p className="banner err" role="alert">{error}</p>}
      <div className="archive-controls"><button className="btn" disabled={busy} onClick={() => setChoice(undefined)}>취소</button>
        <button className="btn" disabled={busy || !count} onClick={remove}>
          {choice === 'all' ? count+'건 모두 지우기' : '선택한 '+count+'건 지우기'}
        </button></div>
    </Modal>}
  </div>
}
