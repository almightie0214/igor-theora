import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent, type RefObject } from 'react'
import { nearest, spread, type Place, type Placed } from './arrange'
import type { Roll } from './Render'

interface Camera { x: number; y: number; k: number }
/** What a frame is held by: its name or its body move it, its right edge makes it wider, its corner gives it any size. */
export type Hold = 'move' | 'edge' | 'corner'

// The frame and its name above it.
const around = (f: Place): Place => ({x: f.x - 8, y: f.y - 30, w: f.w + 16, h: f.h + 38})
function bounds(frames: Place[]): Place {
  const x = Math.min(...frames.map(f => f.x)) - 8, y = Math.min(...frames.map(f => f.y)) - 30
  return {x, y, w: Math.max(...frames.map(f => f.x + f.w)) + 8 - x, h: Math.max(...frames.map(f => f.y + f.h)) + 8 - y}
}
const clampZoom = (k: number) => Math.max(.05, Math.min(3, k))
function fit(board: HTMLElement, r: Place, pad: number): Camera {
  const bw = board.clientWidth, bh = board.clientHeight
  const k = clampZoom(Math.min((bw - pad * 2) / r.w, (bh - pad * 2) / r.h))
  return {k, x: (bw - r.w * k) / 2 - r.x * k, y: (bh - r.h * k) / 2 - r.y * k}
}
/** One frame by itself. A long page that would be too small to read is shown from its top instead. */
function fitOne(board: HTMLElement, f: Place): Camera {
  const r = around(f), whole = fit(board, r, 40), k = clampZoom(Math.min(1, (board.clientWidth - 80) / r.w))
  return whole.k >= k * .6 ? whole : {k, x: (board.clientWidth - r.w * k) / 2 - r.x * k, y: 16 - r.y * k}
}
function zoomAt(c: Camera, k: number, mx: number, my: number): Camera {
  k = clampZoom(k)
  return {k, x: mx - (mx - c.x) * k / c.k, y: my - (my - c.y) * k / c.k}
}
/** The wheel over a page that is taller than the board reads on in it. */
function readOn(c: Camera, f: Place, by: number, high: number): Camera {
  const top = 16 - (f.y - 30) * c.k, end = high - 16 - (f.y + f.h) * c.k
  return {...c, y: Math.max(Math.min(end, c.y), Math.min(Math.max(top, c.y), c.y - by))}
}
const wheelZoom = (by: number) => Math.exp(-by * 0.0015)
const snap = (n: number) => Math.round(n / 8) * 8

interface Held<F> { x: number; y: number; pointer: number; camera: Camera; moved: boolean; frame?: F; by?: Hold; from: F[]; now?: F[] }

/** What part of a board is seen, and what the pointer does on it: it draws the board along, or moves and resizes a frame.
 * ready says that the frames have their sizes, chosen is the one to show first, and once more when again changes. Another frame that comes
 * is shown with them, unless the person looks at a part of their own choice. high is how tall a frame gets at a width.
 * A frame that grows pushes the others aside, one dropped on another goes to the nearest free place; dropped is told where all of them lie then. */
export function useBoard<F extends Placed>({board, frames, ready, chosen, again, press, high, dropped}: {
  board: RefObject<HTMLDivElement | null>; frames: F[]; ready: boolean; chosen: string; again: number
  press: (name: string) => void; high: (f: F, w: number) => number; dropped: (now: F[], name: string, by: Hold) => void
}) {
  const [camera, setCamera] = useState<Camera>({x: 0, y: 0, k: 1}), [ease, setEase] = useState(false), [open, setOpen] = useState(false)
  const [live, setLive] = useState<{name: string; now: F[]}>()
  // Fit once the frames and the board's size are known: the chosen frame, or all of them.
  const fitted = useRef({due: '', count: 0}), own = useRef(false), any = !!frames.length, due = chosen + '\n' + again
  useLayoutEffect(() => {
    const b = board.current, last = fitted.current
    if (!b || !ready || !frames.length || last.due === due && (last.count === frames.length || own.current)) return
    const update = () => {
      if (b.clientWidth < 100) return
      const first = frames.find(f => f.name === chosen)
      setCamera(first ? fitOne(b, first) : fit(b, bounds(frames), 24))
      setOpen(true)
      fitted.current = {due, count: frames.length}
      own.current = false
      watch.disconnect()
    }
    const watch = new ResizeObserver(update)
    watch.observe(b)
    update()
    return () => watch.disconnect()
  }, [frames, ready, due])
  useEffect(() => {
    const b = board.current
    if (!b) return
    const wheel = (e: WheelEvent) => {
      e.preventDefault()
      const r = b.getBoundingClientRect()
      go(c => zoomAt(c, c.k * wheelZoom(e.deltaY), e.clientX - r.left, e.clientY - r.top))
    }
    b.addEventListener('wheel', wheel, {passive: false})
    return () => b.removeEventListener('wheel', wheel)
  }, [any])
  /** The person goes to another part of the board. */
  function go(to: Camera | ((c: Camera) => Camera), ease = false) {
    own.current = true
    setEase(ease)
    setCamera(to)
  }
  const show = (to: Camera | ((c: Camera) => Camera)) => go(to, true)

  const held = useRef<Held<F>>(undefined), {k} = camera
  /** A finger, and a frame too large to be seen whole, draw the board along: that is how the rest of it is reached. */
  function holdOf(on: HTMLElement, f: F | undefined, touch: boolean): Hold | undefined {
    if (!f) return
    if (on.closest('.corner')) return 'corner'
    if (on.closest('.edge')) return 'edge'
    const b = board.current!
    return on.closest('.ctop') || !touch && f.w * k <= b.clientWidth && f.h * k <= b.clientHeight ? 'move' : undefined
  }
  function draw({frame, by, from}: Held<F>, dx: number, dy: number): F[] {
    const f = frame!, others = from.filter(o => o.name !== f.name)
    if (by === 'move') return [{...f, x: snap(f.x + dx), y: snap(f.y + dy)}, ...others]
    const w = Math.max(120, snap(f.w + dx)), h = by === 'edge' ? high(f, w) : Math.max(80, snap(f.h + dy))
    return spread([{...f, w, h}], others, from)
  }
  function release(e: PointerEvent<HTMLElement>) {
    const h = held.current
    if (!h || h.pointer !== e.pointerId) return
    held.current = undefined
    e.currentTarget.classList.remove('pan')
    setLive(undefined)
    return h
  }
  return {
    camera, ease, open, moving: live?.name,
    /** The frames as they lie while one is held. */
    frames: live ? frames.map(f => { const at = live.now.find(l => l.name === f.name); return at ? {...f, x: at.x, y: at.y, w: at.w, h: at.h} : f }) : frames,
    frame: (name: string) => { const f = frames.find(f => f.name === name); if (f) show(fitOne(board.current!, f)) },
    all: () => show(fit(board.current!, bounds(frames), 24)),
    /** Without a size to come to, the frames get their own. */
    zoom: (by?: number) => show(c => zoomAt(c, by ? c.k * by : 1, board.current!.clientWidth / 2, board.current!.clientHeight / 2)),
    /** What the wheel or a finger does over a frame that takes them itself. */
    roll(name: string, {how, by: [dx, dy], at}: Roll) {
      const f = frames.find(f => f.name === name), b = board.current
      if (!f || !b) return
      go(c => how === 'touch' ? {...c, x: c.x + dx, y: c.y + dy}
        : how === 'wheel' && f.h * c.k > b.clientHeight ? readOn(c, f, dy, b.clientHeight)
        : zoomAt(c, c.k * wheelZoom(dy), c.x + (f.x + at[0]) * c.k, c.y + (f.y + at[1]) * c.k))
    },
    pointer: {
      onPointerDown(e: PointerEvent<HTMLElement>) {
        const on = e.target as HTMLElement
        if (e.button || on.closest('button, .zoombar, .cbubble')) return
        const frame = frames.find(f => f.name === on.closest<HTMLElement>('[data-frame]')?.dataset.frame)
        held.current = {x: e.clientX, y: e.clientY, pointer: e.pointerId, camera, moved: false, frame, by: holdOf(on, frame, e.pointerType === 'touch'), from: frames}
        e.currentTarget.setPointerCapture(e.pointerId)
      },
      onPointerMove(e: PointerEvent<HTMLElement>) {
        const h = held.current
        if (!h || h.pointer !== e.pointerId) return
        const dx = e.clientX - h.x, dy = e.clientY - h.y
        if (!h.moved && Math.hypot(dx, dy) < 4) return
        if (!h.moved && h.by !== 'edge' && h.by !== 'corner') e.currentTarget.classList.add('pan')
        h.moved = true
        if (!h.by) return go({...h.camera, x: h.camera.x + dx, y: h.camera.y + dy})
        setEase(false)
        h.now = draw(h, dx / k, dy / k)
        setLive({name: h.frame!.name, now: h.now})
      },
      onPointerUp(e: PointerEvent<HTMLElement>) {
        const h = release(e)
        if (!h) return
        if (!h.moved) return press(h.frame?.name ?? '')
        if (!h.by || !h.now) return
        const [at, ...others] = h.now
        dropped(h.by === 'move' ? [{...at, ...nearest(at, others)}, ...others] : h.now, at.name, h.by)
      },
      onPointerCancel: release,
      onLostPointerCapture: release,
    },
  }
}
