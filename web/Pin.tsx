import { createContext, useEffect, useRef, useState, type PointerEvent } from 'react'
import { createPortal } from 'react-dom'
import { CommentBubble } from './Code'
import { say } from './text'

/** A point of a picture, or a box in it when it has a size, in hundredths of the picture's width and height. */
export interface Spot { x: number; y: number; w: number; h: number }
export const spotName = ({x, y, w, h}: Spot) => say('왼쪽 {x}%, 위 {y}%', {x, y}) + (w || h ? ', ' + say('폭 {w}%, 높이 {h}%', {w, h}) : '')

/** Takes a comment on a picture that is open big; about is what the comment calls it. Without it there is no message to send one with. */
export const PictureComments = createContext<((about: string, at: Spot, text: string) => void) | undefined>(undefined)

const part = (n: number) => Math.round(100 * Math.max(0, Math.min(1, n)))

/** Lies over a picture while a place of it is to be pointed at: a press takes a point, a drag a box, and there a comment is written. */
export function Pin({label, add}: {label: string; add: (at: Spot, text: string) => void}) {
  const layer = useRef<HTMLDivElement>(null), from = useRef<{x: number; y: number}>(undefined)
  const [spot, setSpot] = useState<Spot>(), [writing, setWriting] = useState<{left: number; top: number; in: Element}>()
  const place = (e: PointerEvent) => {
    const box = layer.current!.getBoundingClientRect()
    return {x: part((e.clientX - box.left) / box.width), y: part((e.clientY - box.top) / box.height)}
  }
  function drag(e: PointerEvent) {
    const a = from.current, b = place(e)
    if (!a) return
    const spot = {x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), w: Math.abs(a.x - b.x), h: Math.abs(a.y - b.y)}
    setSpot(spot)
    return spot
  }
  function write(e: PointerEvent) {
    // What is under it does not take the end of the drag for its own.
    e.stopPropagation()
    const spot = drag(e)
    from.current = undefined
    if (!spot) return
    // A hand that shook meant a point.
    const {x, y, w, h} = spot.w < 2 && spot.h < 2 ? {...spot, w: 0, h: 0} : spot
    setSpot({x, y, w, h})
    const holder = layer.current!.closest('.board, dialog')!, outer = holder.getBoundingClientRect(), box = layer.current!.getBoundingClientRect()
    const under = box.top - outer.top + box.height * (y + h) / 100 + 12, over = box.top - outer.top + box.height * y / 100 - 108
    setWriting({in: holder, left: Math.max(8, Math.min(box.left - outer.left + box.width * x / 100, outer.width - 288)), top: under + 100 > outer.height ? Math.max(8, over) : under})
  }
  const drop = () => { from.current = undefined; setSpot(undefined); setWriting(undefined) }
  return <div ref={layer} className="pins" role="group" aria-label={label}
    onPointerDown={e => {
      if (e.button) return
      e.stopPropagation()
      e.currentTarget.setPointerCapture(e.pointerId)
      setWriting(undefined)
      from.current = place(e)
      drag(e)
    }} onPointerMove={drag} onPointerUp={write} onPointerCancel={drop}>
    {spot && <i className={spot.w || spot.h ? 'pinbox' : 'pinbox dot'} style={{left: spot.x + '%', top: spot.y + '%', width: spot.w + '%', height: spot.h + '%'}}/>}
    {spot && writing && createPortal(<div onPointerDown={e => e.stopPropagation()}><CommentBubble key={spotName(spot)} style={{left: writing.left, top: writing.top}} label={label} where={spotName(spot)}
      save={text => { add(spot, text); drop() }} close={drop}/></div>, writing.in)}
  </div>
}

/** Escape ends the comment being written first, then the pointing, and only then closes what the picture is in. */
export function usePinning() {
  const [pinning, setPinning] = useState(false)
  useEffect(() => {
    if (!pinning) return
    const leave = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || (e.target as Element).closest('.cbubble')) return
      e.preventDefault()
      setPinning(false)
    }
    // What the picture is in listens on the document too, and did before this.
    document.addEventListener('keydown', leave, true)
    return () => document.removeEventListener('keydown', leave, true)
  }, [pinning])
  return [pinning, setPinning] as const
}
