import { createContext, useContext, useState, type ReactNode } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { IconButton } from './icons'
import { useContextMenu } from './menu'
import { say } from './text'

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
    } catch (e) { setError(say('클립보드에 복사할 수 없음 · {error}', {error: errorText(e)})) }
  }
  return {copy, error, setError}
}

export function CopyPathButton({base, path}: {base: string; path: string}) {
  const {copy, error} = usePathCopy(base, path)
  return <><IconButton name="copy" label={say('경로 복사')} onClick={copy}/>
    {error && <span role="alert" className="interp">{error}</span>}</>
}

export function useFileActions(conversation: string, path: string, absolute?: string) {
  const base = conversationEndpoint(conversation)
  const {copy, error, setError} = usePathCopy(base, path, absolute)
  async function reveal() {
    setError('')
    try { await request(base + '/reveal', {path}) }
    catch (e) { setError(say('탐색기에서 열 수 없음 · {error}', {error: errorText(e)})) }
  }
  return {copy, reveal, error}
}

/** A plain press opens a file in the panel. With Ctrl it opens outside the console, where this screen's computer has the file. */
export const outside = (e: {ctrlKey: boolean; metaKey: boolean}, canReveal?: boolean) => !!canReveal && (e.ctrlKey || e.metaKey)

/** children are the words that name the file, in place of its path. */
export function FileLink({path, line, children}: {path: string; line?: number; children?: ReactNode}) {
  const context = useContext(OpenFile)
  const name = path + (line ? ':' + line : ''), label = children ?? name
  const {copy, reveal, error} = useFileActions(context?.conversation ?? '', path)
  const open = () => context?.open(path, line)
  const {show, box, trigger, onKeyDown, choose} = useContextMenu(e => outside(e, context?.canReveal) ? void reveal() : open())
  if (!context) return <code>{label}</code>
  return <span ref={box} onKeyDown={onKeyDown}>
    <button className="flink" title={children ? name : context.canReveal ? say('패널에서 보기 · Ctrl+누르기는 탐색기') : say('패널에서 보기')} {...trigger}>{label}</button>
    {show && <span className="menu on card file-menu" role="menu" aria-label={name}>
      <button role="menuitem" onClick={() => choose(open)}>{say('패널에서 보기')}</button>
      <button role="menuitem" onClick={() => choose(copy)}>{say('경로 복사')}</button>
      {context.canReveal && <button role="menuitem" onClick={() => choose(reveal)}>{say('탐색기에서 열기')}</button>}
    </span>}
    {error && <span role="alert" className="interp">{error}</span>}
  </span>
}
