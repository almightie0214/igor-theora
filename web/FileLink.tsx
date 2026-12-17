import { createContext, useContext, useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { IconButton } from './icons'
import { useContextMenu } from './menu'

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

export function FileLink({path, line}: {path: string; line?: number}) {
  const context = useContext(OpenFile)
  const label = path + (line ? ':' + line : '')
  const open = () => context?.open(path, line)
  const {show, box, trigger, onKeyDown, choose} = useContextMenu(open)
  const {copy, reveal, error} = useFileActions(context?.conversation ?? '', path)
  if (!context) return <code>{label}</code>
  return <span ref={box} onKeyDown={onKeyDown}>
    <button className="flink" title="패널에서 보기" {...trigger}>{label}</button>
    {show && <span className="menu on card file-menu" role="menu" aria-label={label}>
      <button role="menuitem" onClick={() => choose(open)}>패널에서 보기</button>
      <button role="menuitem" onClick={() => choose(copy)}>경로 복사</button>
      {context.canReveal && <button role="menuitem" onClick={() => choose(reveal)}>탐색기에서 열기</button>}
    </span>}
    {error && <span role="alert" className="interp">{error}</span>}
  </span>
}
