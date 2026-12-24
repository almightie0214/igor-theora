import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent, type RefObject } from 'react'

export interface Place { x: number; y: number; w: number; h: number }
interface Camera { x: number; y: number; k: number }
type Placed = Place & {name: string}

// The frame and its name above it.
const around = (f: Place): Place => ({x: f.x - 8, y: f.y - 30, w: f.w + 16, h: f.h + 38})
function bounds(frames: Place[]): Place {
  const x = Math.min(...frames.map(f => f.x)) - 8, y = Math.min(...frames.map(f => f.y)) - 30
  return {x, y, w: Math.max(...frames.map(f => f.x + f.w)) + 8 - x, h: Math.max(...frames.map(f => f.y + f.h)) + 8 - y}
}
const clampZoom = (k: number) => Math.max(.2, Math.min(3, k))
function fit(board: HTMLElement, r: Place, pad: number): Camera {
  const bw = board.clientWidth, bh = board.clientHeight
  const k = clampZoom(Math.min((bw - pad * 2) / r.w, (bh - pad * 2) / r.h))
  return {k, x: (bw - r.w * k) / 2 - r.x * k, y: (bh - r.h * k) / 2 - r.y * k}
}
function zoomAt(c: Camera, k: number, mx: number, my: number): Camera {
  k = clampZoom(k)
  return {k, x: mx - (mx - c.x) * k / c.k, y: my - (my - c.y) * k / c.k}
}
const snap = (n: number) => Math.round(n / 8) * 8

/** What part of a board is seen, and what the pointer does on it: it draws the board along, a frame by its head, or the corner of one.
 * chosen is the frame to show first; place is told where one lies while it is drawn and, at last, where it was dropped. */
export function useBoard<F extends Placed>({board, frames, chosen, press, place}: {
  board: RefObject<HTMLDivElement | null>; frames: F[]; chosen: string; press: (name: string) => void; place: (name: string, at: Place | undefined, dropped: boolean) => void
}) {
  const [camera, setCamera] = useState<Camera>({x: 0, y: 0, k: 1}), [ease, setEase] = useState(false)
  // Fit once the frames and the board's size are known: the chosen frame, or all of them.
  const fitted = useRef(''), any = !!frames.length
  useLayoutEffect(() => {
    const b = board.current
    if (!b || !frames.length || fitted.current === chosen + '\n' + frames.length) return
    const update = () => {
      if (b.clientWidth < 100) return
      const first = frames.find(f => f.name === chosen)
      setCamera(fit(b, first ? around(first) : bounds(frames), first ? 40 : 24))
      fitted.current = chosen + '\n' + frames.length
      watch.disconnect()
    }
    const watch = new ResizeObserver(update)
    watch.observe(b)
    update()
    return () => watch.disconnect()
  }, [frames, chosen])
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
  }, [any])
  function show(camera: Camera | ((c: Camera) => Camera)) { setEase(true); setCamera(camera) }

  const held = useRef<{x: number; y: number; pointer: number; camera: Camera; moved: boolean; frame?: F; by: 'board' | 'head' | 'corner'; at?: Place}>(undefined)
  const {k} = camera
  return {
    camera, ease,
    frame: (name: string) => { const f = frames.find(f => f.name === name); if (f) show(fit(board.current!, around(f), 40)) },
    all: () => show(fit(board.current!, bounds(frames), 24)),
    /** Without a size to come to, the frames get their own. */
    zoom: (by?: number) => show(c => zoomAt(c, by ? c.k * by : 1, board.current!.clientWidth / 2, board.current!.clientHeight / 2)),
    pointer: {
      onPointerDown(e: PointerEvent<HTMLElement>) {
        const on = e.target as HTMLElement
        if (e.button || on.closest('button, .zoombar, .cbubble')) return
        held.current = {x: e.clientX, y: e.clientY, pointer: e.pointerId, camera, moved: false,
          frame: frames.find(f => f.name === on.closest<HTMLElement>('[data-frame]')?.dataset.frame), by: on.closest('.ctop') ? 'head' : on.closest('.corner') ? 'corner' : 'board'}
        e.currentTarget.setPointerCapture(e.pointerId)
      },
      onPointerMove(e: PointerEvent<HTMLElement>) {
        const h = held.current
        if (!h || h.pointer !== e.pointerId) return
        const dx = e.clientX - h.x, dy = e.clientY - h.y
        if (!h.moved && Math.hypot(dx, dy) < 4) return
        if (!h.moved && h.by === 'board') e.currentTarget.classList.add('pan')
        h.moved = true
        if (!h.frame || h.by === 'board') { setEase(false); return setCamera({...h.camera, x: h.camera.x + dx, y: h.camera.y + dy}) }
        const {x, y, w, h: high} = h.frame
        h.at = h.by === 'head' ? {x: snap(x + dx / k), y: snap(y + dy / k), w, h: high} : {x, y, w: Math.max(120, snap(w + dx / k)), h: Math.max(80, snap(high + dy / k))}
        place(h.frame.name, h.at, false)
      },
      onPointerUp(e: PointerEvent<HTMLElement>) {
        const h = held.current
        if (!h || h.pointer !== e.pointerId) return
        held.current = undefined
        e.currentTarget.classList.remove('pan')
        if (!h.moved) press(h.frame?.name ?? '')
        else if (h.at) place(h.frame!.name, h.at, true)
      },
      onPointerCancel(e: PointerEvent<HTMLElement>) {
        const h = held.current
        held.current = undefined
        e.currentTarget.classList.remove('pan')
        if (h?.at) place(h.frame!.name, undefined, false)
      },
    },
  }
}
