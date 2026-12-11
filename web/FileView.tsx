import { useMemo } from 'react'
import { conversationEndpoint } from './api'
import { CodeLines, type AddComment } from './Code'
import { useRead } from './useRead'

interface FileText { path: string; text?: string; image?: string; binary?: boolean; size: number; truncated: boolean }

const size = (n: number) => n < 1024 ? n + 'B' : n < 1 << 20 ? Math.round(n / 1024) + 'KB' : (n / (1 << 20)).toFixed(1) + 'MB'

/** A file the chat named, read-only, with its line highlighted. HTML and SVG show as source here. */
export function FileView({conversation, path, line, version, commented, add}: {
  conversation: string; path: string; line: number; version: string; commented: Set<string>; add: AddComment
}) {
  const read = useRead<FileText>(conversationEndpoint(conversation) + '/file?' + new URLSearchParams({path}), version)
  const file = read?.data
  const lines = useMemo(() => (file?.text ?? '').replace(/\n$/, '').split('\n').map((text, i) => ({n: i + 1, kind: '' as const, text})), [file?.text])
  return <div className="pbody fview">
    {!read && <div className="dim" role="status">읽는 중…</div>}
    {read?.error && <div role="alert" className="interp">{read.error}</div>}
    {file?.image && <img className="fimage" src={file.image} alt={path}/>}
    {file?.binary && <div className="dim fnote">이진 파일 · {size(file.size)}</div>}
    {file?.text !== undefined && !file.binary && !file.image && <CodeLines path={path} turn="" lines={lines} hit={{line}} commented={commented} add={add} label={path}/>}
    {file?.truncated && <div className="dim fnote">{size(file.size)} 중 앞 512KB</div>}
  </div>
}
