import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { conversationEndpoint, panelPath, request } from './api'
import { arrange, type Placed } from './arrange'
import { CanvasFrame, highOf, isSame, isSized, sizeOf, type Frame, type Kept, type Measured } from './CanvasFrame'
import { CommentBubble, type AddComment } from './Code'
import type { ToolCall, View } from './conversation'
import { Icon, IconButton } from './icons'
import { Pin, usePinning } from './Pin'
import { itemOf } from './route'
import { SaveToProject } from './SaveCanvas'
import { toastFailure } from './Toast'
import { useBoard, type Hold } from './useBoard'
import { useRead } from './useRead'
import { Loading } from './Loading'
import { say } from './text'

/** What the assistant put on the canvas since the person last said or answered something, or since its last turn ended. */
export interface Put {
  /** The last call that did, and what ended before the first, 0 when that is further back than what was read. */
  id: number; since: number
  /** The frame that it put there, or the whole canvas if there are several, as the panel keeps it. */
  item: string
  /** The person has seen what the conversation told by then. */
  seen: boolean
}
const puts = (c: ToolCall) => c.name === 'canvas_put' && !c.status
export function lastPut(view?: View): Put | undefined {
  const items = view?.items ?? [], last = items.findLastIndex(it => it.calls?.some(puts))
  if (last < 0 || !view?.canvas.frames) return
  const before = items.findLastIndex((it, i) => i < last && ['human', 'question', 'plan', 'done'].includes(it.kind))
  const calls = items.slice(before + 1, last + 1).flatMap(it => it.calls?.filter(puts) ?? []), [name, ...others] = new Set(calls.map(c => c.target.trim()))
  return {id: calls.at(-1)!.id, since: items[before]?.id ?? 0, seen: items[last].recorded_at <= view.seen_at,
    item: itemOf(panelPath(view.id, 'canvas', {frame: others.length ? '' : name, put: calls[0].id}))}
}

/** The conversation's canvas: drag to move around, wheel or buttons to zoom, press a frame to see it alone, use what is in it and comment on it,
 * drag it to place it, and its right edge or its corner to resize it. Frames come as large as their content and never cover each other. */
export function Canvas({conversation, version, frame, put, add}: {
  conversation: string; version: number; /** The one to show, or all of them, and once more when put changes. */ frame: string; put: number; add: AddComment
}) {
  const path = conversationEndpoint(conversation) + '/canvas', read = useRead<{frames: Frame[]}>(path, version)
  // Where the person has put frames since they were last read.
  const [moved, setMoved] = useState<Record<string, Kept>>({}), [sizes, setSizes] = useState<Record<string, Measured>>({})
  useEffect(() => setMoved({}), [read?.data])
  const kept = useMemo(() => (read?.data?.frames ?? []).map(({x, y, w, h, ...f}): Frame => ({...f, ...(moved[f.name] ?? {x, y, w, h})})), [read?.data, moved])
  const laid = useMemo(() => arrange(kept.map(f => ({name: f.name, x: f.x, y: f.y, ...sizeOf(f, sizes[f.name])}))), [kept, sizes])
  // look is the frame to show; n counts how often it was asked for.
  const [selected, setSelected] = useState(frame), [look, setLook] = useState({name: frame, n: 0})
  const [comment, setComment] = useState<{name: string; top: number; left: number}>()
  const [saving, setSaving] = useState(false), [pinning, setPinning] = usePinning()
  useEffect(() => { setSelected(frame); setLook(({n}) => ({name: frame, n: n + 1})) }, [frame, put])
  const keptOf = (name: string) => kept.find(f => f.name === name)!
  const box = useRef<HTMLDivElement>(null), board = useBoard({board: box, frames: laid, chosen: look.name, again: look.n, dropped, ready: kept.every(f => isSized(f, sizes[f.name])),
    high: (f, w) => highOf(keptOf(f.name), w, sizes[f.name]),
    press: name => { setSelected(name); setComment(undefined); board.frame(name) }})
  const {camera: {x, y, k}} = board
  function dropped(now: Placed[], name: string, by: Hold) {
    place(now, name, by === 'move' ? undefined : f => by === 'edge' ? {w: f.w, h: keptOf(name).h} : {w: f.w, h: f.h})
  }
  /** Keeps every frame where it is seen, so none jumps when another one moves. size is the one the person gives the named frame. */
  function place(now: Placed[], name: string, size?: (f: Placed) => Kept) {
    const places = Object.fromEntries(now.map(f => {
      const {w, h} = f.name === name && size ? size(f) : keptOf(f.name)
      return [f.name, {x: f.x, y: f.y, w, h}]
    }))
    setMoved(places)
    request(path, {places}, undefined, 'PUT').catch(e => { setMoved({}); toastFailure(e) })
  }
  function openComment(name: string, button: HTMLElement) {
    const b = box.current!.getBoundingClientRect(), r = button.closest('.cframe')!.getBoundingClientRect()
    setComment({name, left: Math.max(8, Math.min(r.right - b.left - 280, b.width - 288)), top: Math.max(8, Math.min(r.top - b.top + 8, b.height - 120))})
  }
  const about = (name: string, text: string) => ({canvas: name, path: '', line: 0, range: '', quote: '', text})
  const actions = (f: Frame) => <>
    {f.name === selected && <button className="ib cplus" title={say('이 화면에 댓글')} aria-label={say('{name}에 댓글', {name: f.name})} onClick={e => openComment(f.name, e.currentTarget)}><Icon name="comment"/></button>}
    {!f.error && !!(f.w || f.h) && <IconButton name="fit" label={say('내용 크기에 맞추기')} onClick={() => { place(laid, f.name, () => ({})); setLook(({n}) => ({name: f.name, n: n + 1})) }}/>}</>
  return <>
    <div className="fbar">{!!kept.length && <IconButton name="point" label={pinning ? say('짚기 끄기') : say('짚어서 댓글')} aria-pressed={pinning} onClick={() => { setComment(undefined); setPinning(!pinning) }}/>}
      <span className="what" aria-live="polite">{pinning ? say('한 곳을 누르거나 네모로 끄세요') : kept.some(f => f.name === selected) ? say('안을 눌러 쓰고, 이름을 끌어 옮기세요') : say('화면 {n}개', {n: kept.length})}</span>
      <button className="s-text" title={say('프로젝트 폴더에 복사')} disabled={!kept.length} onClick={() => setSaving(true)}><Icon name="save"/>{say('프로젝트에 저장')}</button></div>
    <div className="pbody flush">
      {read?.error && <div role="alert" className="interp">{read.error}</div>}
      {!read && <Loading/>}
      {read?.data && !kept.length && <div className="dim fnote">{say('캔버스에 화면이 없음')}</div>}
      {!!kept.length && <div className={pinning ? 'board pinning' : 'board'} ref={box} {...board.pointer} style={{backgroundSize: `${(k < .5 ? 80 : 20) * k}px ${(k < .5 ? 80 : 20) * k}px`, backgroundPosition: `${x}px ${y}px`}}>
        <div className={'world' + (board.ease ? ' ease' : '') + (board.open ? '' : ' unseen')} style={{transform: `translate(${x}px,${y}px) scale(${k})`, '--k': k} as CSSProperties}>
          {kept.map((f, i) => <CanvasFrame key={f.file} frame={f} at={board.frames[i]} selected={f.name === selected} live={f.name === selected && !pinning} roll={r => board.roll(f.name, r)} moving={f.name === board.moving} actions={actions(f)}
            measured={m => setSizes(all => isSame(all[f.name], m) ? all : {...all, [f.name]: m})}>
            {pinning && <Pin label={say('캔버스 {name} 댓글', {name: f.name})} add={(at, text) => { setPinning(false); add({...about(f.name, text), at}) }}/>}</CanvasFrame>)}
        </div>
        <div className="zoombar"><IconButton name="minus" label={say('축소')} onClick={() => board.zoom(.8)}/>
          <button className="qbtn" title={say('100%로')} aria-label={say('100%로')} onClick={() => board.zoom()}>{Math.round(k * 100)}%</button>
          <IconButton name="plus" label={say('확대')} onClick={() => board.zoom(1.25)}/><IconButton name="fit" label={say('전체 보기')} onClick={board.all}/></div>
        {comment && <CommentBubble key={comment.name} style={{top: comment.top, left: comment.left}} label={say('캔버스 {name} 댓글', {name: comment.name})} where={say('캔버스 {name}', {name: comment.name})}
          save={text => { add(about(comment.name, text)); setComment(undefined) }} close={() => setComment(undefined)}/>}
      </div>}
    </div>
    {saving && <SaveToProject conversation={conversation} frames={kept} selected={kept.some(f => f.name === selected) ? selected : ''} close={() => setSaving(false)}/>}
  </>
}
