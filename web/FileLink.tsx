import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type MouseEvent, type PointerEvent } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { IconButton } from './icons'
import { useMenu } from './menu'

export const OpenFile = createContext<{
  open: (path: string, line?: number) => void
  conversation: string
  canReveal?: boolean
} | undefined>(undefined)

function usePathCopy(base: string, path: string, absolute?: string) {
  const [error, setError] = useState('')
  async function copy() {
    setError('')
    try {
      if (absolute) { await navigator.clipboard.writeText(absolute); return }
      const resolved = request<{path: string}>(base + '/file-path?' + new URLSearchParams({path}))
      // Safari requires write() during the click, before the server responds.
      if (typeof ClipboardItem === 'undefined') {
        await navigator.clipboard.writeText((await resolved).path)
      } else {
        const text = resolved.then(file => new Blob([file.path], {type: 'text/plain'}))
        await navigator.clipboard.write([new ClipboardItem({'text/plain': text})])
      }
    } catch (e) { setError('클립보드에 복사할 수 없음 · ' + errorText(e)) }
  }
  return {copy, error, setError}
}

export function CopyPathButton({base, path}: {base: string; path: string}) {
  const {copy, error} = usePathCopy(base, path)
  return <><IconButton name="copy" label="경로 복사" onClick={copy}/>
    {error && <span role="alert" className="interp">{error}</span>}</>
}

export function useFileActions(conversation: string, path: string, absolute?: string) {
  const base = conversationEndpoint(conversation)
  const {copy, error, setError} = usePathCopy(base, path, absolute)
  async function reveal() {
    setError('')
    try { await request(base + '/reveal', {path}) }
    catch (e) { setError('탐색기에서 열 수 없음 · ' + errorText(e)) }
  }
  return {copy, reveal, error}
}

function useLongPress(open: (button: HTMLButtonElement, x: number, y: number) => void) {
  const press = useRef<{timer: number; x: number; y: number} | null>(null)
  const suppressClick = useRef(false)
  function cancel() {
    if (press.current) window.clearTimeout(press.current.timer)
    press.current = null
  }
  useEffect(() => cancel, [])
  function start(e: PointerEvent<HTMLButtonElement>) {
    cancel()
    suppressClick.current = false
    if (e.pointerType !== 'touch') return
    const {currentTarget, clientX: x, clientY: y} = e
    const timer = window.setTimeout(() => {
      press.current = null
      suppressClick.current = true
      open(currentTarget, x, y)
    }, 500)
    press.current = {timer, x, y}
  }
  function move(e: PointerEvent) {
    const p = press.current
    if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > 8) {
      cancel()
      suppressClick.current = true
    }
  }
  function contextMenu(e: MouseEvent<HTMLButtonElement>) {
    e.preventDefault()
    const touching = press.current !== null
    cancel()
    if (suppressClick.current) return
    suppressClick.current = touching
    open(e.currentTarget, e.clientX, e.clientY)
  }
  return {suppressClick, cancel, start, move, contextMenu}
}

export function FileLink({path, line}: {path: string; line?: number}) {
  const context = useContext(OpenFile)
  const label = path + (line ? ':' + line : '')
  const {show, setShow, box, onKeyDown} = useMenu<HTMLSpanElement>()
  const [point, setPoint] = useState({x: 0, y: 0})
  const {copy, reveal, error} = useFileActions(context?.conversation ?? '', path)
  const touch = useLongPress(menu)
  useLayoutEffect(() => {
    if (!show) return
    const menu = box.current?.querySelector<HTMLElement>('[role=menu]')
    if (!menu) return
    menu.style.left = Math.max(4, Math.min(point.x, innerWidth - menu.offsetWidth - 4)) + 'px'
    menu.style.top = Math.max(4, Math.min(point.y, innerHeight - menu.offsetHeight - 4)) + 'px'
    const chat = box.current?.closest('.chat')
    const close = () => setShow(false)
    const focus = (e: FocusEvent) => { if (!box.current?.contains(e.target as Node)) close() }
    chat?.addEventListener('scroll', close)
    document.addEventListener('focusin', focus)
    return () => {
      chat?.removeEventListener('scroll', close)
      document.removeEventListener('focusin', focus)
    }
  }, [show, point, box, setShow])
  if (!context) return <code>{label}</code>
  function menu(button: HTMLButtonElement, x?: number, y?: number) {
    const rect = button.getBoundingClientRect()
    setPoint({x: x ?? rect.left, y: y ?? rect.bottom})
    setShow(true)
  }
  function choose(action: () => void) {
    touch.suppressClick.current = false
    setShow(false)
    box.current?.querySelector('button')?.focus({preventScroll: true})
    action()
  }
  const open = () => context.open(path, line)
  return <span ref={box} onKeyDown={onKeyDown}>
    <button className="flink" title="패널에서 보기" aria-haspopup="menu" aria-expanded={show}
      onPointerDown={touch.start} onPointerMove={touch.move} onPointerUp={touch.cancel} onPointerCancel={touch.cancel}
      onClick={e => {
        if (touch.suppressClick.current) {e.preventDefault(); touch.suppressClick.current = false; return}
        setShow(false)
        open()
      }}
      onContextMenu={touch.contextMenu}
      onKeyDown={e => {
        touch.suppressClick.current = false
        if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
          e.preventDefault()
          menu(e.currentTarget)
        }
      }}>{label}</button>
    {show && <span className="menu on card file-menu" role="menu" aria-label={label}>
      <button role="menuitem" onClick={() => choose(open)}>패널에서 보기</button>
      <button role="menuitem" onClick={() => choose(copy)}>경로 복사</button>
      {context.canReveal && <button role="menuitem" onClick={() => choose(reveal)}>탐색기에서 열기</button>}
    </span>}
    {error && <span role="alert" className="interp">{error}</span>}
  </span>
}
