import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { conversationEndpoint, request } from './api'
import { CommentBubble, type AddComment } from './Code'
import { Icon, IconButton } from './icons'
import { Pin, usePinning } from './Pin'
import { GetDrawing, Render } from './Render'
import { SaveToProject } from './SaveCanvas'
import { toastFailure } from './Toast'
import { useBoard, type Place } from './useBoard'
import { useRead } from './useRead'
import { Loading } from './Loading'
import { say } from './text'

export interface Frame extends Place { name: string; file: string; kind: 'html' | 'svg' | 'png'; html?: string; image?: string; error?: string }

/** The conversation's canvas: drag to move around, wheel or buttons to zoom, press a frame to see it alone and comment on it,
 * drag its name or its corner to place it. */
export function Canvas({conversation, version, frame, add}: {
  conversation: string; version: number; frame: string; add: AddComment
}) {
  const path = conversationEndpoint(conversation) + '/canvas', read = useRead<{frames: Frame[]}>(path, version)
  // Where the person has put frames since they were last read.
  const [placed, setPlaced] = useState<Record<string, Place>>({})
  useEffect(() => setPlaced({}), [read?.data])
  const frames = useMemo(() => (read?.data?.frames ?? []).map(f => ({...f, ...placed[f.name]})), [read?.data, placed])
  const [selected, setSelected] = useState(frame)
  const [comment, setComment] = useState<{name: string; top: number; left: number}>()
  const [saving, setSaving] = useState(false), [pinning, setPinning] = usePinning()
  useEffect(() => { setSelected(frame) }, [frame])
  const box = useRef<HTMLDivElement>(null), board = useBoard({board: box, frames, chosen: frame, place,
    press: name => { setSelected(name); setComment(undefined); board.frame(name) }})
  const {camera: {x, y, k}} = board
  function place(name: string, at: Place | undefined, dropped: boolean) {
    const put = (at?: Place) => setPlaced(({[name]: _, ...rest}) => at ? {...rest, [name]: at} : rest)
    put(at)
    if (at && dropped) request(path + '/' + encodeURIComponent(name), at, undefined, 'PUT').catch(e => { put(); toastFailure(e) })
  }
  function openComment(name: string, button: HTMLElement) {
    const b = box.current!.getBoundingClientRect(), r = button.closest('.cframe')!.getBoundingClientRect()
    setComment({name, left: Math.max(8, Math.min(r.right - b.left - 280, b.width - 288)), top: Math.max(8, Math.min(r.top - b.top + 8, b.height - 120))})
  }
  const about = (name: string, text: string) => ({canvas: name, path: '', line: 0, range: '', quote: '', text})
  return <>
    <div className="fbar">{!!frames.length && <IconButton name="point" label={pinning ? say('짚기 끄기') : say('짚어서 댓글')} aria-pressed={pinning} onClick={() => { setComment(undefined); setPinning(!pinning) }}/>}
      <span className="what" aria-live="polite">{pinning ? say('한 곳을 누르거나 네모로 끄세요') : say('화면 {n}개', {n: frames.length})}</span>
      <button className="s-text" title={say('프로젝트 폴더에 복사')} disabled={!frames.length} onClick={() => setSaving(true)}><Icon name="save"/>{say('프로젝트에 저장')}</button></div>
    <div className="pbody flush">
      {read?.error && <div role="alert" className="interp">{read.error}</div>}
      {!read && <Loading/>}
      {read?.data && !frames.length && <div className="dim fnote">{say('캔버스에 화면이 없음')}</div>}
      {!!frames.length && <div className={pinning ? 'board pinning' : 'board'} ref={box} {...board.pointer} style={{backgroundSize: `${20 * k}px ${20 * k}px`, backgroundPosition: `${x}px ${y}px`}}>
        <div className={'world' + (board.ease ? ' ease' : '')} style={{transform: `translate(${x}px,${y}px) scale(${k})`, '--k': k} as CSSProperties}>
          {frames.map(f => <div key={f.file} className={'cframe' + (f.name === selected ? ' sel' : '')} data-frame={f.name} style={{left: f.x, top: f.y, width: f.w, height: f.h, '--w': f.w} as CSSProperties}>
            <div className="ctop"><span className="cn">{f.name}</span>
              {f.name === selected && <button className="ib cplus" title={say('이 화면에 댓글')} aria-label={say('{name}에 댓글', {name: f.name})} onClick={e => openComment(f.name, e.currentTarget)}><Icon name="comment"/></button>}
              {!f.error && <GetDrawing title={f.name} html={f.html} image={f.image} width={f.w}/>}</div>
            <div className="cb">{f.error ? <div role="alert" className="interp">{f.error}</div>
              : f.image ? <img src={f.image} alt={f.name}/> : <Render html={f.html || ''} title={f.name} size="clip"/>}
              {pinning && <Pin label={say('캔버스 {name} 댓글', {name: f.name})} add={(at, text) => { setPinning(false); add({...about(f.name, text), at}) }}/>}</div>
            <i className="corner"/></div>)}
        </div>
        <div className="zoombar"><IconButton name="minus" label={say('축소')} onClick={() => board.zoom(.8)}/>
          <button className="qbtn" title={say('100%로')} aria-label={say('100%로')} onClick={() => board.zoom()}>{Math.round(k * 100)}%</button>
          <IconButton name="plus" label={say('확대')} onClick={() => board.zoom(1.25)}/><IconButton name="fit" label={say('전체 보기')} onClick={board.all}/></div>
        {comment && <CommentBubble key={comment.name} style={{top: comment.top, left: comment.left}} label={say('캔버스 {name} 댓글', {name: comment.name})} where={say('캔버스 {name}', {name: comment.name})}
          save={text => { add(about(comment.name, text)); setComment(undefined) }} close={() => setComment(undefined)}/>}
      </div>}
    </div>
    {saving && <SaveToProject conversation={conversation} frames={frames} selected={frames.some(f => f.name === selected) ? selected : ''} close={() => setSaving(false)}/>}
  </>
}
