import { createContext, useContext, useLayoutEffect, useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { useMenu } from './menu'

export const OpenFile = createContext<{
  open: (path: string, line?: number) => void
  conversation: string
  canReveal?: boolean
} | undefined>(undefined)

export function useFileActions(conversation: string, path: string, absolute?: string) {
  const [error, setError] = useState('')
  const base = conversationEndpoint(conversation)
  async function copy() {
    setError('')
    try {
      const resolved = absolute ?? (await request<{path: string}>(base + '/file-path?' + new URLSearchParams({path}))).path
      await navigator.clipboard.writeText(resolved)
    } catch (e) { setError('클립보드에 복사할 수 없음 · ' + errorText(e)) }
  }
  async function reveal() {
    setError('')
    try { await request(base + '/reveal', {path}) }
    catch (e) { setError('탐색기에서 열 수 없음 · ' + errorText(e)) }
  }
  return {copy, reveal, error}
}

export function FileLink({path, line}: {path: string; line?: number}) {
  const context = useContext(OpenFile)
  const label = path + (line ? ':' + line : '')
  const {show, setShow, box, onKeyDown} = useMenu<HTMLSpanElement>()
  const [point, setPoint] = useState({x: 0, y: 0})
  const {copy, reveal, error} = useFileActions(context?.conversation ?? '', path)
  useLayoutEffect(() => {
    if (!show) return
    const menu = box.current?.querySelector<HTMLElement>('[role=menu]')
    if (!menu) return
    menu.style.left = Math.max(4, Math.min(point.x, innerWidth - menu.offsetWidth - 4)) + 'px'
    menu.style.top = Math.max(4, Math.min(point.y, innerHeight - menu.offsetHeight - 4)) + 'px'
  }, [show, point, box])
  if (!context) return <code>{label}</code>
  function menu(button: HTMLButtonElement, x?: number, y?: number) {
    const rect = button.getBoundingClientRect()
    setPoint({x: x ?? rect.left, y: y ?? rect.bottom})
    setShow(true)
  }
  function choose(action: () => void) {
    setShow(false)
    box.current?.querySelector('button')?.focus({preventScroll: true})
    action()
  }
  const open = () => context.open(path, line)
  return <span ref={box} onKeyDown={onKeyDown}>
    <button className="flink" title="패널에서 보기" aria-haspopup="menu" aria-expanded={show}
      onClick={() => {setShow(false); open()}}
      onContextMenu={e => {e.preventDefault(); menu(e.currentTarget, e.clientX, e.clientY)}}
      onKeyDown={e => {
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
