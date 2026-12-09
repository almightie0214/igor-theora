import { useEffect, useRef, type PointerEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { Dialog } from '@astryxdesign/core/Dialog'
import { Icon } from './icons'

export function SettingsDialog({title, close, children, footer}: {title:string; close:()=>void; children:ReactNode; footer:ReactNode}) {
  return <Dialog isOpen width={440} className="s-dialog" aria-label={title} onOpenChange={open => {if (!open) close()}}>
    <header>{title}</header><div className="s-dialog-body">{children}</div><footer>{footer}</footer>
  </Dialog>
}

export function OrderHandle({label,index,count,move}: {label:string; index:number; count:number; move:(from:number,to:number)=>void}) {
  const active = useRef<{id:number; row:HTMLElement; over?:HTMLElement}>(undefined)
  function clear() {
    const drag = active.current
    if (drag) {
      delete drag.row.dataset.dragging
      if (drag.over) delete drag.over.dataset.drop
      active.current = undefined
    }
  }
  useEffect(() => clear,[])
  function pointAt(e:PointerEvent<HTMLButtonElement>) {
    const drag = active.current
    if (!drag || drag.id !== e.pointerId) return
    const hit = document.elementFromPoint(e.clientX,e.clientY)?.closest<HTMLElement>('[data-order-row]')
    if (drag.over) delete drag.over.dataset.drop
    drag.over = undefined
    if (!hit || hit === drag.row || hit.parentElement !== drag.row.parentElement) return
    drag.over = hit
    const rows = Array.from(hit.parentElement!.querySelectorAll(':scope > [data-order-row]'))
    const to = rows.indexOf(hit)
    hit.dataset.drop = to > index ? 'after' : 'before'
    return to
  }
  return <button type="button" className="s-grip" aria-label={label} title="끌어서 순서 변경 · Alt+위/아래"
    onKeyDown={e => {
      if (!e.altKey || !['ArrowUp','ArrowDown'].includes(e.key)) return
      e.preventDefault()
      const next = index + (e.key === 'ArrowUp' ? -1 : 1)
      if (next < 0 || next >= count) return
      const list = e.currentTarget.closest('[data-order-row]')?.parentElement
      // React may move the focused node or reuse its position for another item.
      flushSync(() => move(index,next))
      list?.querySelectorAll<HTMLButtonElement>(':scope > [data-order-row] .s-grip')[next]?.focus()
    }}
    onPointerDown={e => {
      if (e.button !== 0 || !e.isPrimary) return
      const row = e.currentTarget.closest<HTMLElement>('[data-order-row]')
      if (!row) return
      active.current = {id:e.pointerId,row}
      row.dataset.dragging = ''
      e.currentTarget.setPointerCapture(e.pointerId)
    }}
    onPointerMove={pointAt} onPointerCancel={clear} onLostPointerCapture={clear}
    onPointerUp={e => {
      const to = pointAt(e)
      clear()
      if (to !== undefined) move(index,to)
    }}><Icon name="grip"/></button>
}

export function reordered<T>(list:T[],from:number,to:number) {
  const next = [...list]
  next.splice(to,0,...next.splice(from,1))
  return next
}
