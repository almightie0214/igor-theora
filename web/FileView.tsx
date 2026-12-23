import { useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { conversationEndpoint } from './api'
import { CodeLines, type AddComment } from './Code'
import { languageOf } from './colours'
import { base, cellsOf, fileShape, getFile, rawUrl, size, type FileText } from './files'
import { Icon, IconButton } from './icons'
import { Viewer } from './ImageViewer'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { Leads, linesForFile } from './open'
import { Pdf } from './Pdf'
import { openUnder } from './PointMenu'
import { Render } from './Render'
import { Table } from './Table'
import { say } from './text'
import { useRead } from './useRead'

const table = /\.(csv|tsv)$/i, words = /\.(md|markdown|mdx)$/i, page = /\.(html?|svg)$/i, rows = 2000

/** A file of this computer, to be read. One that is made to be drawn is, with its source one button away. */
export function FileView({conversation, path, line, version, commented, add, here, changes}: {
  conversation: string; path: string; line: number; version: string; commented: Set<string>; add: AddComment; here?: boolean
  /** Shows what the conversation did to the file. */
  changes: () => void
}) {
  const read = useRead<FileText>(conversationEndpoint(conversation) + '/file?' + new URLSearchParams({path}), version), file = read?.data
  const [source, setSource] = useState(!!line)
  // A line is one of the source.
  useEffect(() => { if (line) setSource(true) }, [line])
  const text = file?.text, whole = text !== undefined && !file!.truncated
  const drawn = file?.drawn !== undefined || whole && (table.test(path) || words.test(path) || page.test(path)), folders = path.split(/[\\/]/).slice(0, -1)
  return <>
    <div className="fbar">
      <span className="crumbs" title={path}>{folders.length > 0 && <span>{folders.join('/')}/</span>}<b>{base(path)}</b></span>
      {drawn && <IconButton name={source ? 'eye' : 'code'} label={source ? say('그려 보기') : say('원문 보기')} onClick={() => setSource(!source)}/>}
      <IconButton name="more" label={say('파일 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, path, [linesForFile(conversation, path, here)])}/>
    </div>
    {!read && <Loading/>}
    {read?.error && <div role="alert" className="interp">{read.error}</div>}
    {file && <Contents key={String(drawn && !source)} conversation={conversation} path={path} file={file} drawn={drawn && !source} changes={changes}>
      <CodeLines path={path} turn="" text={text} language={languageOf(path)} hit={{line}} commented={commented} add={add} label={path}/>
    </Contents>}
  </>
}

/** What stands in the place of a file that cannot be shown. */
const Instead = ({mark, name, note, children}: {mark: string; name: string; note?: string; children: ReactNode}) =>
  <div className="pbody"><div className="instead"><Icon name={fileShape(mark)}/><b>{name}</b>{note && <span className="dim">{note}</span>}<div className="row">{children}</div></div></div>

function Contents({conversation, path, file, drawn, changes, children}: {conversation: string; path: string; file: FileText; drawn: boolean; changes: () => void; children: ReactNode}) {
  const url = rawUrl(conversation, path, file.modified), {type = '', text = ''} = file
  const [silent, setSilent] = useState(false)
  if (file.gone) return <Instead mark={path} name={say('파일이 없습니다')}><button type="button" className="btn" onClick={changes}>{say('변경에서 보기')}</button></Instead>
  if (type.startsWith('image/')) return <div className="pbody"><Picture url={url} name={base(path)} bytes={file.size}/></div>
  if (type === 'application/pdf') return <div className="pbody flush"><Pdf url={url} name={base(path)}/></div>
  if (/^(audio|video)\//.test(type) && !silent) {
    // The browser may not know how the sound or the pictures are packed.
    const player = {src: url, controls: true, preload: 'metadata', onError: () => setSilent(true), 'aria-label': base(path)}
    return <div className="pbody"><div className="instead">{type.startsWith('audio/') ? <audio {...player}/> : <video {...player}/>}</div></div>
  }
  if (file.binary || type) return <Instead mark={path} name={base(path)} note={size(file.size)}>
    <button type="button" className="btn" onClick={() => getFile(conversation, path)}><Icon name="dl"/>{say('받기')}</button></Instead>
  if (drawn && page.test(path)) return <div className="pbody flush"><Render html={text} title={path}/></div>
  if (drawn && table.test(path)) return <div className="pbody doc"><Cells text={text} separator={/\.tsv$/i.test(path) ? '\t' : ','}/></div>
  if (drawn) return <div className="pbody doc"><Words path={path} text={file.drawn ?? text}/></div>
  return <div className="pbody fview">{children}
    {file.truncated && <div className="dim fnote">{say('{size} 중 앞 512KB', {size: size(file.size)})} <button type="button" className="btn" onClick={() => getFile(conversation, path)}>{say('받기')}</button></div>}</div>
}

/** The paths a text names are seen from the folder it is in. */
function Words({path, text}: {path: string; text: string}) {
  const leads = useContext(Leads), folder = path.split(/[\\/]/).slice(0, -1).join('/')
  const here = useMemo(() => leads.files ? {...leads, files: {...leads.files, folder}} : leads, [leads, folder])
  return <Leads value={here}><Markdown text={text}/></Leads>
}

function Cells({text, separator}: {text: string; separator: string}) {
  const [head, ...body] = useMemo(() => cellsOf(text, separator, rows + 2), [text, separator]), wide = Math.max(...[head, ...body.slice(0, rows)].map(row => row.length))
  const row = (cells: string[]) => Array.from({length: wide}, (_, i) => ({text: cells[i] ?? '', body: cells[i]}))
  return <>{body.length > rows && <p className="dim">{say('앞 {n}줄까지 보입니다', {n: rows.toLocaleString()})}</p>}<Table whole head={row(head)} rows={body.slice(0, rows).map(row)} align={[]}/></>
}

function Picture({url, name, bytes}: {url: string; name: string; bytes: number}) {
  const [big, setBig] = useState(false)
  const [dots, setDots] = useState('')
  return <figure className="fpicture"><button type="button" aria-label={say('크게')} title={say('크게')} onClick={() => setBig(true)}>
    <img src={url} alt={name} onLoad={e => setDots(e.currentTarget.naturalWidth + ' × ' + e.currentTarget.naturalHeight)}/></button>
    <figcaption>{[dots, size(bytes)].filter(Boolean).join(' · ')}</figcaption>
    {big && <Viewer images={[{url, name}]} close={() => setBig(false)}/>}</figure>
}
