import { useContext, useRef, useState, type CSSProperties, type DragEvent, type ReactNode, type Ref, type SyntheticEvent } from 'react'
import { placeType } from './Attachments'
import { IconButton } from './icons'
import { readPreference, savePreference } from './layout'
import { Rename, Rows } from './rows'
import { Named, type About } from './TabBar'
import { say } from './text'
import './panes.css'

/** How a side of the tab stands on the screen. */
export interface PaneProps {
  /** Whether it is the side in use, and what makes it that. */
  on: boolean; use: () => void
  /** Out of sight, though the panel shows something of it. */
  hidden?: boolean
  /** Its name, while another stands beside it. */
  head?: ReactNode
}

/** One side of the tab. The person takes it into use by pressing in it or by bringing the focus there. */
export function Pane({on, use, hidden, head, ref, children}: PaneProps & {ref?: Ref<HTMLElement>; children: ReactNode}) {
  function touched(e: SyntheticEvent) {
    const at = e.target as Element
    // What this side shows in the panel tells its events here too, and is not in it. Closing a side does not use it first.
    if (!on && e.currentTarget.contains(at) && !at.closest('.pane-head button')) use()
  }
  return <section className={on ? 'main on' : 'main'} hidden={hidden} ref={ref} onPointerDownCapture={touched} onFocusCapture={touched}>{head}{children}</section>
}

export function PaneHead({of, children, close}: {of: About; children?: ReactNode; close: () => void}) {
  const {open, renaming} = useContext(Rows)
  return <header className="pane-head" onContextMenu={e => { e.preventDefault(); open(of.id, 'title', {x: e.clientX, y: e.clientY}) }}>
    {renaming?.place === 'title' && renaming.id === of.id ? <Rename id={of.id} title={of.name} place="title"/> : <b title={of.name}><Named of={of}/></b>}
    <span className="gap"/>{children}
    <IconButton name="close" label={say('이쪽 닫기')} onClick={close}/>
  </header>
}

const key = 'theora.split'

/** The sides of the tab, with the line between two. Rows and tabs dragged over them can be let go on either half. */
export function Panes({pair, drop, children: [first, second]}: {pair: boolean; drop?: (address: string, side: 0 | 1) => void; children: ReactNode[]}) {
  const box = useRef<HTMLDivElement>(null)
  const [cut, setCut] = useState(() => Number(readPreference(key)) || 50), at = pair ? cut : 50
  const [held, setHeld] = useState(false)
  const [spot, setSpot] = useState<0 | 1>()
  function resize(value: number) {
    // Neither side gets narrower than what a conversation needs.
    const least = Math.max(30, Math.min(50, 40000 / box.current!.clientWidth)), next = Math.round(10 * Math.max(least, Math.min(100 - least, value))) / 10
    setCut(next)
    savePreference(key, String(next))
  }
  const share = (x: number) => { const {left, width} = box.current!.getBoundingClientRect(); return 100 * (x - left) / width }
  const carries = (e: DragEvent) => !!drop && e.dataTransfer.types.includes(placeType)
  return <div className={pair ? 'panes two' : 'panes'} ref={box} style={{'--split': cut + '%'} as CSSProperties}
    // Before the message box, which would take the words of what is dragged.
    onDragOverCapture={e => {
      if (!carries(e)) return
      e.preventDefault()
      e.stopPropagation()
      e.dataTransfer.dropEffect = 'move'
      setSpot(share(e.clientX) > at ? 1 : 0)
    }}
    onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setSpot(undefined) }}
    onDropCapture={e => {
      if (!carries(e)) return
      e.preventDefault()
      e.stopPropagation()
      setSpot(undefined)
      drop!(e.dataTransfer.getData(placeType), share(e.clientX) > at ? 1 : 0)
    }}>
    {first}
    {pair && <div className={held ? 'split-grip held' : 'split-grip'} role="separator" tabIndex={0} aria-label={say('두 대화의 폭 바꾸기')} title={say('끌어서 두 대화의 폭 바꾸기 · 두 번 누르면 반반')}
      aria-orientation="vertical" aria-valuemin={30} aria-valuemax={70} aria-valuenow={Math.round(cut)}
      onDoubleClick={() => resize(50)}
      onKeyDown={e => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
        e.preventDefault()
        resize(cut + (e.key === 'ArrowLeft' ? -2 : 2))
      }}
      onPointerDown={e => {
        if (e.button !== 0 || !e.isPrimary) return
        e.preventDefault()
        e.currentTarget.setPointerCapture(e.pointerId)
        setHeld(true)
      }}
      onPointerMove={e => { if (held) resize(share(e.clientX)) }} onLostPointerCapture={() => setHeld(false)}/>}
    {second}
    {spot !== undefined && <div className="dropzone" style={{left: spot * at + '%', width: (spot ? 100 - at : at) + '%'}}><span>{pair ? say('이쪽을 바꿔 열기') : spot ? say('오른쪽에 열기') : say('왼쪽에 열기')}</span></div>}
  </div>
}
