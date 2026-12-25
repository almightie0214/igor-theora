import { useContext, useRef, useState, type CSSProperties, type DragEvent, type ReactNode, type Ref, type SyntheticEvent } from 'react'
import { placeType } from './Attachments'
import { IconButton } from './icons'
import { Rename, Rows } from './rows'
import { Named, type About } from './TabBar'
import { say } from './text'
import { useCut } from './useCut'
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
    {renaming?.place === 'title' && renaming.id === of.id ? <Rename id={of.id} title={of.name} place="title"/> : <b title={of.name}><Named of={of} open/></b>}
    <span className="gap"/>{children}
    <IconButton name="close" label={say('이쪽 닫기')} onClick={close}/>
  </header>
}

/** The sides of the tab, with the line between two. Rows and tabs dragged over them can be let go on either half. */
export function Panes({pair, drop, children: [first, second]}: {pair: boolean; drop?: (address: string, side: 0 | 1) => void; children: ReactNode[]}) {
  const box = useRef<HTMLDivElement>(null)
  // Neither side gets narrower than what a conversation needs.
  const {cut, share, line} = useCut('theora.split', box, true, 400, say('두 대화의 폭 바꾸기'), say('끌어서 두 대화의 폭 바꾸기 · 두 번 누르면 반반')), at = pair ? cut : 50
  const [spot, setSpot] = useState<0 | 1>()
  const carries = (e: DragEvent) => !!drop && e.dataTransfer.types.includes(placeType)
  return <div className={pair ? 'panes two' : 'panes'} ref={box} style={{'--split': cut + '%'} as CSSProperties}
    // Before the message box, which would take the words of what is dragged.
    onDragOverCapture={e => {
      if (!carries(e)) return
      e.preventDefault()
      e.stopPropagation()
      e.dataTransfer.dropEffect = 'move'
      setSpot(share(e) > at ? 1 : 0)
    }}
    onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setSpot(undefined) }}
    onDropCapture={e => {
      if (!carries(e)) return
      e.preventDefault()
      e.stopPropagation()
      setSpot(undefined)
      drop!(e.dataTransfer.getData(placeType), share(e) > at ? 1 : 0)
    }}>
    {first}
    {pair && <div {...line}/>}
    {second}
    {spot !== undefined && <div className="dropzone" style={{left: spot * at + '%', width: (spot ? 100 - at : at) + '%'}}><span>{pair ? say('이쪽을 바꿔 열기') : spot ? say('오른쪽에 열기') : say('왼쪽에 열기')}</span></div>}
  </div>
}
