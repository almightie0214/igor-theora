import { useEffect, useRef, type PointerEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { Dialog } from '@astryxdesign/core/Dialog'
import { Icon } from './icons'
import { say } from './text'

export function SettingsDialog({title, close, children, footer}: {title:string; close:()=>void; children:ReactNode; footer:ReactNode}) {
  return <Dialog isOpen width="27.5rem" className="s-dialog" aria-label={title} onOpenChange={open => {if (!open) close()}}>
    <header>{title}</header><div className="s-dialog-body">{children}</div><footer>{footer}</footer>
  </Dialog>
}

export function Choices({label, values, value, set}: {label: string; values: [string, string][]; value: string; set: (v: string) => void}) {
  return <div className="s-seg" role="group" aria-label={label}>{values.map(([key, name]) =>
    <button type="button" key={key} aria-pressed={value === key} onClick={() => set(key)}>{name}</button>)}</div>
}

/** One row and whatever the list shows under it before the next row (a note, an error), which move together. */
interface Block {parts:HTMLElement[]; top:number; bottom:number}

interface Drag {
  id:number; from:number; to:number; list:HTMLElement; blocks:Block[]; ghost:HTMLElement
  grab:number; listTop:number; stop:()=>void
}

function blocksOf(list:HTMLElement) {
  const blocks:Block[] = []
  for (const child of Array.from(list.children) as HTMLElement[]) {
    if (child.matches('[data-order-row]')) blocks.push({parts:[child],top:0,bottom:0})
    else if (blocks.length && !child.matches('.order-ghost')) blocks.at(-1)!.parts.push(child)
  }
  for (const b of blocks) {
    b.top = b.parts[0].getBoundingClientRect().top
    b.bottom = Math.max(...b.parts.map(p => p.getBoundingClientRect().bottom))
  }
  return blocks
}

/** A fresh copy of the row that follows the pointer, so the person sees what they carry. It sits in the same
 * list to keep the row's styles, and leaves the order and the accessibility tree alone. */
function ghostOf(row:HTMLElement) {
  const ghost = row.cloneNode(true) as HTMLElement
  ghost.removeAttribute('data-order-row')
  ghost.removeAttribute('data-dragging')
  ghost.classList.add('order-ghost')
  ghost.setAttribute('aria-hidden','true')
  ghost.inert = true
  // A copied field shows its markup value, not what the person typed or chose.
  const from = row.querySelectorAll<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>('input,select,textarea')
  ghost.querySelectorAll<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>('input,select,textarea').forEach((field,i) => {
    field.removeAttribute('id')
    field.value = from[i].value
    if (field instanceof HTMLInputElement) field.checked = (from[i] as HTMLInputElement).checked
  })
  const rect = row.getBoundingClientRect()
  Object.assign(ghost.style,{position:'fixed',left:rect.left+'px',top:rect.top+'px',width:rect.width+'px',height:rect.height+'px',margin:'0'})
  row.parentElement!.append(ghost)
  // A transformed ancestor (an open dialog) moves fixed boxes; correct by what actually landed.
  const placed = ghost.getBoundingClientRect()
  ghost.style.left = rect.left*2 - placed.left+'px'
  ghost.style.top = rect.top*2 - placed.top+'px'
  return ghost
}

/** Where the carried row would land, and every other row slid out of its way to show that. */
function preview(drag:Drag, pointerY:number) {
  const {blocks,from} = drag
  const scrolled = drag.list.getBoundingClientRect().top - drag.listTop
  const own = blocks[from]
  const height = own.bottom - own.top
  const first = blocks[0].top + scrolled, last = blocks.at(-1)!.bottom + scrolled
  const top = Math.min(Math.max(pointerY - drag.grab, first - height/2), last - height/2)
  drag.ghost.style.transform = 'translateY('+(top - (own.top + scrolled))+'px)'
  const middle = top - scrolled + height/2
  let to = 0
  blocks.forEach((b,i) => {if (i !== from && (b.top + b.bottom)/2 < middle) to++})
  if (to === drag.to) return drag.to
  drag.to = to
  // The step a row moves is the carried block plus the space between rows.
  const gap = blocks.length > 1 ? (from + 1 < blocks.length ? blocks[from+1].top - own.bottom : own.top - blocks[from-1].bottom) : 0
  const step = height + gap
  blocks.forEach((b,i) => {
    const shift = i === from ? (to > from ? blocks[to].bottom - own.bottom : to < from ? blocks[to].top - own.top : 0) :
      from < i && i <= to ? -step : to <= i && i < from ? step : 0
    for (const part of b.parts) part.style.transform = shift ? 'translateY('+shift+'px)' : ''
  })
  return to
}

export function OrderHandle({label,index,count,move}: {label:string; index:number; count:number; move:(from:number,to:number)=>void}) {
  const active = useRef<Drag>(undefined)
  function clear() {
    const drag = active.current
    if (!drag) return
    active.current = undefined
    drag.stop()
    drag.ghost.remove()
    delete drag.list.dataset.sorting
    for (const b of drag.blocks) for (const part of b.parts) {
      part.style.transform = ''
      delete part.dataset.dragging
    }
  }
  useEffect(() => clear,[])
  function follow(e:PointerEvent<HTMLButtonElement>) {
    const drag = active.current
    if (drag && drag.id === e.pointerId) preview(drag,e.clientY)
  }
  return <button type="button" className="s-grip" aria-label={label} title={say('끌어서 순서 변경 · Alt+위/아래')} aria-keyshortcuts="Alt+ArrowUp Alt+ArrowDown"
    onKeyDown={e => {
      if (!e.altKey || !['ArrowUp','ArrowDown'].includes(e.key)) return
      e.preventDefault()
      const next = index + (e.key === 'ArrowUp' ? -1 : 1)
      if (next < 0 || next >= count) return
      const list = e.currentTarget.closest('[data-order-row]')?.parentElement
      // React may move the focused node or reuse its position for another item.
      flushSync(() => move(index,next))
      // A row may hold a list of its own, whose handles come after the one of the row.
      list?.querySelectorAll(':scope > [data-order-row]')[next]?.querySelector<HTMLButtonElement>('.s-grip')?.focus()
    }}
    onPointerDown={e => {
      if (e.button !== 0 || !e.isPrimary) return
      const row = e.currentTarget.closest<HTMLElement>('[data-order-row]')
      const list = row?.parentElement
      if (!row || !list) return
      e.preventDefault()
      clear()
      const blocks = blocksOf(list)
      const from = blocks.findIndex(b => b.parts[0] === row)
      if (from < 0) return
      // Escape puts the row back where it was.
      const escape = (k:KeyboardEvent) => {if (k.key === 'Escape') {k.preventDefault(); k.stopPropagation(); clear()}}
      document.addEventListener('keydown',escape,true)
      const ghost = ghostOf(row)
      active.current = {id:e.pointerId,from,to:from,list,blocks,ghost,grab:e.clientY - blocks[from].top,
        listTop:list.getBoundingClientRect().top,stop:() => document.removeEventListener('keydown',escape,true)}
      for (const part of blocks[from].parts) part.dataset.dragging = ''
      list.dataset.sorting = ''
      e.currentTarget.setPointerCapture(e.pointerId)
    }}
    onPointerMove={follow} onPointerCancel={clear} onLostPointerCapture={clear}
    onPointerUp={e => {
      const drag = active.current
      if (!drag || drag.id !== e.pointerId) return
      const to = preview(drag,e.clientY)
      // Rows drop their slide before the list reorders, so nothing jumps back for a frame.
      drag.list.dataset.settling = ''
      clear()
      if (to !== drag.from) flushSync(() => move(drag.from,to))
      requestAnimationFrame(() => delete drag.list.dataset.settling)
    }}><Icon name="grip"/></button>
}

export function reordered<T>(list:T[],from:number,to:number) {
  const next = [...list]
  next.splice(to,0,...next.splice(from,1))
  return next
}
