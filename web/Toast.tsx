import { useEffect, useState, useSyncExternalStore } from 'react'
import { errorText } from './api'
import { copyWords } from './icons'
import { say } from './text'

interface Notice { text: string; undo?: () => unknown; gone?: () => void; failed?: true }
let shown: Notice | undefined
const listeners = new Set<() => void>()
function show(next?: Notice) {
  const last = shown
  shown = next
  listeners.forEach(listener => listener())
  last?.gone?.()
}
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }

/** Says in the corner what was just done, with a way back where there is one. What can only be done for good waits in gone:
 * it runs when the notice leaves without being undone. */
export const toast = (text: string, undo?: () => unknown, gone?: () => void) => show({text, undo, gone})

/** Says why something asked for was not done. */
export const toastFailure = (e: unknown) => show({text: errorText(e), failed: true})

/** Copies words where no button can show that it was done. */
export const copyAndSay = (text: string, html?: string, told = say('복사했습니다')) =>
  copyWords(text, html).then(() => toast(told), () => toast(say('클립보드에 복사할 수 없음')))

/** Puts it over whatever is open: an open list would hide it. */
const over = (e: HTMLElement | null) => e?.showPopover?.()

export function Toast() {
  const notice = useSyncExternalStore(subscribe, () => shown)
  const [held, setHeld] = useState(false)
  useEffect(() => {
    if (!notice || held) return
    const timer = setTimeout(() => show(), notice.undo || notice.failed ? 6000 : 2600)
    return () => clearTimeout(timer)
  }, [notice, held])
  useEffect(() => {
    const leave = () => show()
    window.addEventListener('pagehide', leave)
    return () => window.removeEventListener('pagehide', leave)
  }, [])
  async function undo() {
    const back = shown?.undo
    if (shown) shown.gone = undefined
    setHeld(false)
    show()
    try { await back?.() } catch (e) { toastFailure(e) }
  }
  return <div role="status">{notice && <div className="toast" popover="manual" ref={over} onPointerEnter={() => setHeld(true)} onPointerLeave={() => setHeld(false)}
    onFocus={() => setHeld(true)} onBlur={() => setHeld(false)}>
    <span>{notice.text}</span>{notice.undo && <button type="button" onClick={() => void undo()}>{say('실행 취소')}</button>}</div>}</div>
}
