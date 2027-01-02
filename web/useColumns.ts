import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { panelMin, panelWidth, readPreference, roomFor, savePreference, sideClamp, sideMax, sideMin } from './layout'
import { useEscape } from './menu'
import { say } from './text'

export function useViewWidth() {
  const [width, setWidth] = useState(window.innerWidth)
  useEffect(() => {
    const resize = () => setWidth(window.innerWidth)
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [])
  return width
}

const firstPanel = 440
/** The widths of the sidebar and the panel beside the conversation, and whether the sidebar is in sight. It is not while the
 * person keeps to the conversation alone. */
export function useColumns(viewWidth: number, phone: boolean, panelOpen: boolean, pair: boolean, alone: boolean) {
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [dragging, setDragging] = useState<'' | 'side' | 'panel'>('')
  const [preferred, setPreferred] = useState(() => Number(readPreference('theora.panel.width')) || firstPanel)
  const [sideWidth, setSideWidth] = useState(() => sideClamp(Number(readPreference('theora.side.width')) || 288))
  // The sidebar turns into a drawer when it would squeeze the conversation below its minimum beside the panel,
  // and dragging it stops where it would.
  const room = roomFor(pair), sideRoom = panelOpen || pair ? viewWidth - (panelOpen ? panelMin : 0) - room : sideMax
  const fitSide = (value: number) => sideClamp(Math.min(value, sideRoom))
  const overlay = phone || sideWidth > sideRoom
  const sidebarWidth = alone || collapsed || overlay ? 0 : sideWidth
  const fitPanel = (value: number) => panelWidth(value, viewWidth, sidebarWidth, room), width = fitPanel(preferred)
  const sideVisible = !alone && (overlay ? drawer : !collapsed)
  useEscape(overlay && sideVisible, () => setDrawer(false))
  function resizePanel(value: number) {
    const next = fitPanel(value)
    setPreferred(next)
    savePreference('theora.panel.width', String(next))
  }
  function resizeSide(value: number) {
    const next = fitSide(value)
    setSideWidth(next)
    savePreference('theora.side.width', String(next))
  }
  const drag = useRef({x: 0, width: 0, pointer: -1})
  useEffect(() => {
    if (!dragging) return
    const start = drag.current
    let next = start.width
    function move(event: PointerEvent) {
      if (event.pointerId !== start.pointer) return
      if (dragging === 'side') setSideWidth(next = fitSide(start.width + event.clientX - start.x))
      else setPreferred(next = fitPanel(start.width + start.x - event.clientX))
    }
    function finish() {
      savePreference(dragging === 'side' ? 'theora.side.width' : 'theora.panel.width', String(next))
      setDragging('')
    }
    function release(event: PointerEvent) {
      if (event.pointerId !== start.pointer) return
      if (event.type === 'pointerup') move(event)
      finish()
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', release)
    window.addEventListener('pointercancel', release)
    window.addEventListener('lostpointercapture', release)
    window.addEventListener('blur', finish)
    return () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', release)
      window.removeEventListener('pointercancel', release)
      window.removeEventListener('lostpointercapture', release)
      window.removeEventListener('blur', finish)
    }
  }, [dragging, viewWidth, sidebarWidth, room])
  /** What a separator between two columns answers to: dragging, the arrow keys and a double click. */
  const grip = (which: 'side' | 'panel', name: string, title: string, min: number, max: number, now: number, resize: (value: number) => void, first: number) => ({
    className: which === 'side' ? 'side-grip' : 'grip', role: 'separator', 'aria-label': name, 'aria-orientation': 'vertical' as const, 'aria-valuemin': min, 'aria-valuemax': max, 'aria-valuenow': now, tabIndex: 0, title,
    onDoubleClick: () => resize(first),
    onKeyDown(e: KeyboardEvent) {
      if (!['ArrowLeft', 'ArrowRight'].includes(e.key)) return
      e.preventDefault()
      resize(now + (e.key === 'ArrowLeft' === (which === 'side') ? -16 : 16))
    },
    onPointerDown(e: ReactPointerEvent<HTMLDivElement>) {
      if (e.button !== 0 || !e.isPrimary) return
      drag.current = {x: e.clientX, width: now, pointer: e.pointerId}
      e.currentTarget.setPointerCapture(e.pointerId)
      setDragging(which)
    },
  })
  return {overlay, drawer: overlay && sideVisible, setDrawer, sideVisible, dragging,
    openSidebar: () => overlay ? setDrawer(true) : setCollapsed(false),
    collapse: () => overlay ? setDrawer(false) : setCollapsed(true),
    style: {'--sw': sidebarWidth + 'px', '--side-w': sideWidth + 'px', '--pw': width + 'px'} as CSSProperties,
    sideGrip: grip('side', say('옆 막대 폭 (끌거나 ←/→)'), say('끌어서 옆 막대 폭 바꾸기 · 두 번 누르면 288'), sideMin, fitSide(sideMax), sideWidth, resizeSide, 288),
    panelGrip: grip('panel', say('패널 폭 (끌거나 ←/→)'), say('끌어서 패널 폭 바꾸기 · 두 번 누르면 440'), panelMin, fitPanel(760), width, resizePanel, firstPanel)}
}
