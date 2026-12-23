import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { conversationEndpoint, errorText, request } from './api'
import type { AddComment } from './Code'
import { Icon, IconButton } from './icons'
import { Render } from './Render'
import { useRead } from './useRead'
import { say } from './text'

interface Frame { name: string; file: string; kind: 'html' | 'svg' | 'png'; x: number; y: number; w: number; h: number; html?: string; image?: string; error?: string }
interface Box { x: number; y: number; w: number; h: number }
interface Camera { x: number; y: number; k: number }

// The frame and its name above it.
const around = (f: Frame): Box => ({x: f.x - 8, y: f.y - 30, w: f.w + 16, h: f.h + 38})
function bounds(frames: Frame[]): Box {
  const x = Math.min(...frames.map(f => f.x)) - 8, y = Math.min(...frames.map(f => f.y)) - 30
  return {x, y, w: Math.max(...frames.map(f => f.x + f.w)) + 8 - x, h: Math.max(...frames.map(f => f.y + f.h)) + 8 - y}
}
const clampZoom = (k: number) => Math.max(.2, Math.min(3, k))
function fit(board: HTMLElement, r: Box, pad: number): Camera {
  const bw = board.clientWidth, bh = board.clientHeight
  const k = clampZoom(Math.min((bw - pad * 2) / r.w, (bh - pad * 2) / r.h))
  return {k, x: (bw - r.w * k) / 2 - r.x * k, y: (bh - r.h * k) / 2 - r.y * k}
}

/** The conversation's canvas: drag to move around, wheel or buttons to zoom, press a frame to see it alone and comment on it. */
export function Canvas({conversation, version, frame, head, add}: {
  conversation: string; version: number; frame: string; head: (extra: ReactNode) => ReactNode; add: AddComment
}) {
  const read = useRead<{frames: Frame[]}>(conversationEndpoint(conversation) + '/canvas', version)
  const frames = read?.data?.frames || []
  const [selected, setSelected] = useState(frame)
  const [camera, setCamera] = useState<Camera>({x: 0, y: 0, k: 1})
  const [ease, setEase] = useState(false)
  const [comment, setComment] = useState<{name: string; top: number; left: number}>()
  const [text, setText] = useState('')
  const [saving, setSaving] = useState(false)
  const board = useRef<HTMLDivElement>(null)
  const pan = useRef<{x: number; y: number; camera: Camera; moved: boolean; frame: string; pointer: number}>(undefined)
  // Fit once the frames and the board's size are known: the chosen frame, or all of them.
  const fitted = useRef('')
  useLayoutEffect(() => {
    const b = board.current
    if (!b || !frames.length || fitted.current === frame + '\n' + frames.length) return
    const update = () => {
      if (b.clientWidth < 100) return
      const chosen = frames.find(f => f.name === frame)
      setCamera(fit(b, chosen ? around(chosen) : bounds(frames), chosen ? 40 : 24))
      fitted.current = frame + '\n' + frames.length
      watch.disconnect()
    }
    const watch = new ResizeObserver(update)
    watch.observe(b)
    update()
    return () => watch.disconnect()
  }, [frames, frame])
  useEffect(() => { setSelected(frame) }, [frame])
  useEffect(() => {
    const b = board.current
    if (!b) return
    const wheel = (e: WheelEvent) => {
      e.preventDefault()
      const r = b.getBoundingClientRect()
      setEase(false)
      setCamera(c => zoomAt(c, c.k * Math.exp(-e.deltaY * 0.0015), e.clientX - r.left, e.clientY - r.top))
    }
    b.addEventListener('wheel', wheel, {passive: false})
    return () => b.removeEventListener('wheel', wheel)
  }, [read?.data])
  function zoomAt(c: Camera, k: number, mx: number, my: number): Camera {
    k = clampZoom(k)
    return {k, x: mx - (mx - c.x) * k / c.k, y: my - (my - c.y) * k / c.k}
  }
  function zoom(how: 'in' | 'out' | 'one' | 'fit') {
    const b = board.current!
    setEase(true)
    if (how === 'fit') setCamera(fit(b, bounds(frames), 24))
    else setCamera(c => zoomAt(c, how === 'one' ? 1 : c.k * (how === 'in' ? 1.25 : .8), b.clientWidth / 2, b.clientHeight / 2))
  }
  function select(name: string) {
    setSelected(name); setComment(undefined)
    const f = frames.find(f => f.name === name)
    if (f) { setEase(true); setCamera(fit(board.current!, around(f), 40)) }
  }
  function openComment(name: string, button: HTMLElement) {
    const b = board.current!.getBoundingClientRect(), r = button.closest('.cframe')!.getBoundingClientRect()
    setText('')
    setComment({name, left: Math.max(8, Math.min(r.right - b.left - 280, b.width - 288)), top: Math.max(8, Math.min(r.top - b.top + 8, b.height - 120))})
  }
  function saveComment() {
    if (comment && text.trim()) add({canvas: comment.name, path: '', line: 0, turn: '', quote: '', text: text.trim()})
    setComment(undefined)
  }
  const saveButton = <button className="s-text" title={say('프로젝트 폴더에 복사')} disabled={!frames.length} onClick={() => setSaving(true)}><Icon name="save"/>{say('프로젝트에 저장')}</button>
  return <>{head(saveButton)}
    <div className="pbody flush">
      {read?.error && <div role="alert" className="interp">{read.error}</div>}
      {!read && <div className="dim" role="status">{say('읽는 중…')}</div>}
      {read?.data && !frames.length && <div className="dim fnote">{say('캔버스에 화면이 없음')}</div>}
      {!!frames.length && <div className="board" ref={board}
        onPointerDown={e => {
          if (e.button !== 0 || (e.target as HTMLElement).closest('.zoombar,.cbubble,.cplus')) return
          pan.current = {x: e.clientX, y: e.clientY, camera, moved: false, pointer: e.pointerId,
            frame: (e.target as HTMLElement).closest<HTMLElement>('[data-frame]')?.dataset.frame ?? ''}
          e.currentTarget.setPointerCapture(e.pointerId)
        }}
        onPointerMove={e => {
          const p = pan.current
          if (!p || p.pointer !== e.pointerId) return
          const dx = e.clientX - p.x, dy = e.clientY - p.y
          if (!p.moved && Math.hypot(dx, dy) < 4) return
          if (!p.moved) { p.moved = true; e.currentTarget.classList.add('pan') }
          setEase(false)
          setCamera({...p.camera, x: p.camera.x + dx, y: p.camera.y + dy})
        }}
        onPointerUp={e => {
          const p = pan.current
          if (!p || p.pointer !== e.pointerId) return
          pan.current = undefined
          e.currentTarget.classList.remove('pan')
          if (!p.moved) select(p.frame)
        }}
        onPointerCancel={e => { pan.current = undefined; e.currentTarget.classList.remove('pan') }}
        style={{backgroundSize: `${20 * camera.k}px ${20 * camera.k}px`, backgroundPosition: `${camera.x}px ${camera.y}px`}}>
        <div className={'world' + (ease ? ' ease' : '')} style={{transform: `translate(${camera.x}px,${camera.y}px) scale(${camera.k})`}}>
          {frames.map(f => <div key={f.file} className={'cframe' + (f.name === selected ? ' sel' : '')} data-frame={f.name} style={{left: f.x, top: f.y, width: f.w, height: f.h}}>
            <span className="cn">{f.name}</span>
            {f.name === selected && <button className="ib cplus" title={say('이 화면에 댓글')} aria-label={say('{name}에 댓글', {name: f.name})} onClick={e => openComment(f.name, e.currentTarget)}><Icon name="comment"/></button>}
            <div className="cb">{f.error ? <div role="alert" className="interp">{f.error}</div>
              : f.image ? <img src={f.image} alt={f.name}/> : <Render html={f.html || ''} title={f.name} size="clip"/>}</div></div>)}
        </div>
        <div className="zoombar"><IconButton name="minus" label={say('축소')} onClick={() => zoom('out')}/>
          <button className="qbtn" title={say('100%로')} aria-label={say('100%로')} onClick={() => zoom('one')}>{Math.round(camera.k * 100)}%</button>
          <IconButton name="plus" label={say('확대')} onClick={() => zoom('in')}/><IconButton name="fit" label={say('전체 보기')} onClick={() => zoom('fit')}/></div>
        {comment && <div className="cbubble" style={{top: comment.top, left: comment.left}} role="group" aria-label={say('캔버스 {name} 댓글', {name: comment.name})}>
          <textarea aria-label={say('댓글')} placeholder={say('댓글')} autoFocus value={text} onChange={e => setText(e.target.value)}
            onKeyDown={e => {
              if (e.key === 'Escape') { e.preventDefault(); setComment(undefined) }
              else if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); saveComment() }
            }}/>
          <div className="row"><span className="dim">{say('캔버스 {name}', {name: comment.name})}</span>
            <button className="btn" onClick={() => setComment(undefined)}>{say('취소')}</button>
            <button className="btn primary" disabled={!text.trim()} onClick={saveComment}>{say('댓글')}</button></div></div>}
      </div>}
    </div>
    {saving && <SaveToProject conversation={conversation} frames={frames} selected={frames.some(f => f.name === selected) ? selected : ''} close={() => setSaving(false)}/>}
  </>
}

/** Copies one frame or all of them into a folder of the project; the copies are the person's files.
 * Files already there are shown and kept; the person may then choose to overwrite them. */
function SaveToProject({conversation, frames, selected, close}: {conversation: string; frames: Frame[]; selected: string; close: () => void}) {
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
  return <Dialog isOpen width={460} className="s-dialog canvas-save" aria-label={say('프로젝트에 저장')} onOpenChange={open => { if (!open) close() }}>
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
