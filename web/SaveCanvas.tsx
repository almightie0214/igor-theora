import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { conversationEndpoint, errorText, request } from './api'
import type { Frame } from './CanvasFrame'
import { say } from './text'

/** Copies one frame or all of them into a folder of the project; the copies are the person's files.
 * Files already there are shown and kept; the person may then choose to overwrite them. */
export function SaveToProject({conversation, frames, selected, close}: {conversation: string; frames: Frame[]; selected: string; close: () => void}) {
  const [scope, setScope] = useState(selected ? 'one' : 'all')
  const [folder, setFolder] = useState('docs/design/')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [existing, setExisting] = useState<string[]>([])
  const chosen = scope === 'one' ? frames.filter(f => f.name === selected) : frames
  const exists = (f: Frame) => existing.some(p => p.replaceAll('\\', '/').endsWith('/' + f.file))
  async function save(overwrite: boolean) {
    setBusy(true); setError('')
    try {
      const names = (overwrite ? chosen.filter(exists) : chosen).map(f => f.name)
      const out = await request<{saved: string[]; existing: string[]}>(conversationEndpoint(conversation) + '/canvas/save', {folder, names, overwrite})
      if (!out.existing.length) return close()
      setExisting(out.existing); setBusy(false)
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  const change = (f: () => void) => { setExisting([]); f() }
  return <Dialog isOpen width="28.75rem" className="s-dialog canvas-save" aria-label={say('프로젝트에 저장')} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{say('프로젝트에 저장')}</h2><div className="s-seg" role="group" aria-label={say('범위')}>
      {([['one', say('고른 화면')], ['all', say('전체')]] as const).map(([k, label]) =>
        <button key={k} aria-pressed={scope === k} disabled={k === 'one' && !selected} onClick={() => change(() => setScope(k))}>{label}</button>)}</div></header>
    <div className="s-dialog-body"><label className="s-field">{say('프로젝트 안 폴더')}<input className="mono-in" value={folder} spellCheck={false} data-autofocus onChange={e => change(() => setFolder(e.target.value))}/></label>
      <div className="plist">{chosen.map(f => <div className="mono" key={f.file}>{folder.replace(/\/?$/, '/') + f.file}{exists(f) && <span className="exists">{' · '}{say('이미 있음')}</span>}</div>)}</div>
      {existing.length > 0 && <div role="status" className="dim">{say('이미 있는 파일은 그대로 두었습니다. 덮어쓰려면 덮어쓰기를 누르세요.')}</div>}
      {error && <div role="alert" className="interp">{error}</div>}</div>
    <footer><button className="btn" onClick={close}>{existing.length ? say('닫기') : say('취소')}</button>
      <button className="btn primary" disabled={busy || !folder.trim()} onClick={() => save(existing.length > 0)}>{existing.length ? say('덮어쓰기') : say('저장')}</button></footer>
  </Dialog>
}
