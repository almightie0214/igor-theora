import { useMemo, useState, type ReactNode } from 'react'
import { conversationEndpoint } from './api'
import { CodeLines, type AddComment } from './Code'
import { useFileActions } from './FileLink'
import { IconButton } from './icons'
import { Render } from './Render'
import { useRead } from './useRead'
import { say } from './text'

interface FileText { path: string; text?: string; image?: string; binary?: boolean; size: number; truncated: boolean }

const size = (n: number) => n < 1024 ? n + 'B' : n < 1 << 20 ? Math.round(n / 1024) + 'KB' : (n / (1 << 20)).toFixed(1) + 'MB'

/** A file the chat named, read-only, with its line highlighted. A whole HTML or SVG file is drawn by the renderer,
 * with its source one button away. */
export function FileView({conversation, path, line, version, commented, add, canReveal, head}: {
  conversation: string; path: string; line: number; version: string; commented: Set<string>; add: AddComment; canReveal?: boolean; head: (extra: ReactNode) => ReactNode
}) {
  const read = useRead<FileText>(conversationEndpoint(conversation) + '/file?' + new URLSearchParams({path}), version)
  const file = read?.data
  const {copy, reveal, error} = useFileActions(conversation, path, file?.path)
  const lines = useMemo(() => (file?.text ?? '').replace(/\n$/, '').split('\n').map((text, i) => ({n: i + 1, kind: '' as const, text})), [file?.text])
  const [source, setSource] = useState(!!line)
  const drawable = /\.(html?|svg)$/i.test(path) && file?.text !== undefined && !file.binary && !file.truncated
  const toggle = drawable && <IconButton name={source ? 'eye' : 'code'} label={source ? say('그린 화면 보기') : say('원문 보기')} onClick={() => setSource(!source)}/>
  const header = <>{head(<>{toggle}
    <IconButton name="copy" label={say('경로 복사')} onClick={copy}/>
    {canReveal && <IconButton name="folder" label={say('탐색기에서 열기')} onClick={reveal}/>}
  </>)}{error && <div role="alert" className="interp">{error}</div>}</>
  if (drawable && !source) return <>{header}<div className="pbody flush"><Render html={file.text!} title={path}/></div></>
  return <>{header}<div className="pbody fview">
    {!read && <div className="dim" role="status">{say('읽는 중…')}</div>}
    {read?.error && <div role="alert" className="interp">{read.error}</div>}
    {file?.image && <img className="fimage" src={file.image} alt={path}/>}
    {file?.binary && <div className="dim fnote">{say('이진 파일 · {size}', {size: size(file.size)})}</div>}
    {file?.text !== undefined && !file.binary && !file.image && <CodeLines path={path} turn="" lines={lines} hit={{line}} commented={commented} add={add} label={path}/>}
    {file?.truncated && <div className="dim fnote">{say('{size} 중 앞 512KB', {size: size(file.size)})}</div>}
  </div></>
}
