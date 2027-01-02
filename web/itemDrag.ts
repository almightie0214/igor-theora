import type { DragEvent as ReactDragEvent, PointerEvent as ReactPointerEvent } from 'react'
import { flushSync } from 'react-dom'
import { pageDragType, placeType } from './Attachments'
import { inApp } from './Desktop'
import { coverPages } from './ownPages'
import { hideTip } from './Tips'

interface Item { title: string; place?: string; hold: (on: boolean) => void }

function fill(data: DataTransfer, item: Item) {
  data.effectAllowed = 'move'
  data.setData(pageDragType, '')
  if (item.place) data.setData(placeType, item.place)
  data.setData('text/plain', item.title)
}

/** A browser can hand the drag to another window. The source can disappear during a drop or a list update,
 * so the end doesn't always bubble. Normal pointer input resumes only after the native drag has ended. */
function nativeDrag(e: ReactDragEvent, item: Item) {
  hideTip()
  fill(e.dataTransfer, item)
  const controller = new AbortController(), options = {signal: controller.signal, capture: true}
  // Leave the source alone until the browser has taken its picture.
  const timer = setTimeout(() => item.hold(true))
  function end() {
    controller.abort()
    clearTimeout(timer)
    item.hold(false)
  }
  e.target.addEventListener('dragend', end, options)
  for (const name of ['pointermove', 'pointerdown', 'dragstart', 'pagehide']) window.addEventListener(name, end, options)
  // Drop handlers still need to know which item is held.
  window.addEventListener('drop', end, {signal: controller.signal})
}

/** Keep moves within the app out of WebView2's system drag loop. Capture on the row, not its button, only
 * after the mouse moves: a press still clicks the button, a release after moving cannot click it. */
function pointerDrag(e: ReactPointerEvent, source: HTMLElement, item: Item) {
  const {pointerId, clientX, clientY} = e
  const controller = new AbortController(), options = {signal: controller.signal, capture: true}
  let preview: HTMLElement | undefined, over: Element | null = null, scroll = 0
  let data: DataTransfer
  function send(to: Element, type: string, at: PointerEvent, relatedTarget: Element | null = null) {
    return !to.dispatchEvent(new DragEvent(type, {bubbles: true, cancelable: true, dataTransfer: data, relatedTarget, clientX: at.clientX, clientY: at.clientY}))
  }
  function visit(at: PointerEvent) {
    const next = document.elementFromPoint(at.clientX, at.clientY)
    if (over && over !== next) send(over, 'dragleave', at, next)
    over = next
    if (next && send(next, 'dragover', at)) return next
  }
  function end() {
    controller.abort()
    cancelAnimationFrame(scroll)
    if (!preview) return
    preview.remove()
    coverPages(false)
    if (source.hasPointerCapture(pointerId)) source.releasePointerCapture(pointerId)
    if (over) send(over, 'dragleave', e.nativeEvent)
    item.hold(false)
  }
  function move(at: PointerEvent) {
    if (at.pointerId !== pointerId) return
    if (!(at.buttons & 1) || !source.isConnected) return end()
    if (!preview) {
      if (Math.hypot(at.clientX - clientX, at.clientY - clientY) < 4) return
      source.setPointerCapture(pointerId)
      data = new DataTransfer()
      fill(data, item)
      hideTip()
      preview = document.createElement('div')
      preview.className = 'moving-item priv'
      preview.textContent = item.title
      preview.setAttribute('aria-hidden', 'true')
      document.body.append(preview)
      coverPages(true)
      flushSync(() => item.hold(true))
    }
    preview.style.transform = `translate(${at.clientX + 12}px, ${at.clientY + 12}px)`
    cancelAnimationFrame(scroll)
    visit(at)
    const list = over?.closest<HTMLElement>('.task-scroll, .tabs, .otabs')
    if (!list) return
    const {left, top, right, bottom} = list.getBoundingClientRect()
    const by = (n: number, low: number, high: number) => n < low + 20 ? -8 : n > high - 20 ? 8 : 0
    const dx = by(at.clientX, left, right), dy = by(at.clientY, top, bottom)
    if (dx || dy) scroll = requestAnimationFrame(() => {
      const {scrollLeft, scrollTop} = list
      list.scrollBy(dx, dy)
      if (scrollLeft !== list.scrollLeft || scrollTop !== list.scrollTop) move(at)
    })
  }
  window.addEventListener('pointermove', move, options)
  window.addEventListener('pointerup', at => {
    if (at.pointerId !== pointerId) return
    try {
      if (!preview || !source.isConnected || at.button !== 0) return
      const target = flushSync(() => visit(at))
      if (target) send(target, 'drop', at)
    } finally { end() }
  }, options)
  for (const name of ['lostpointercapture', 'pointercancel'] as const) window.addEventListener(name, at => { if (at.pointerId === pointerId) end() }, options)
  window.addEventListener('keydown', key => {
    if (key.key !== 'Escape' || !preview) return
    key.preventDefault()
    key.stopPropagation()
    end()
  }, options)
  window.addEventListener('pointerdown', end, options)
  window.addEventListener('blur', end, {signal: controller.signal})
  window.addEventListener('pagehide', end, options)
}

/** One set of destinations for both ways of moving a row or tab. Files from outside always use native drops. */
export function itemDrag(selector: string, read: (source: HTMLElement) => Item) {
  if (inApp()) return {onPointerDownCapture(e: ReactPointerEvent) {
    if (e.button || !e.isPrimary || e.pointerType !== 'mouse') return
    const source = (e.target as Element).closest<HTMLElement>(selector)
    if (source) pointerDrag(e, source, read(source))
  }}
  return {onDragStart(e: ReactDragEvent) {
    const source = (e.target as Element).closest<HTMLElement>(selector)
    if (source) nativeDrag(e, read(source))
  }}
}
