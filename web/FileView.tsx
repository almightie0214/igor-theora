import { Fragment, useContext, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { conversationEndpoint } from './api'
import { CodeLines, type AddComment } from './Code'
import { languageOf } from './colours'
import type { View } from './conversation'
import { FileTree, findInTree, isMarked, reveal, setTree, useTree } from './FileTree'
import { base, cellsOf, fileShape, getFile, inProject, isAbsolute, rawUrl, size, type FileText } from './files'
import { Icon, IconButton } from './icons'
import { Viewer } from './ImageViewer'
import { Loading } from './Loading'
import { useTextScale } from './look'
import { useLooking } from './looking'
import { Markdown } from './Markdown'
import { Leads, linesForFile, openHere } from './open'
import { Pdf } from './Pdf'
import { openUnder } from './PointMenu'
import { Render } from './Render'
import { Table } from './Table'
import { say } from './text'
import { toast } from './Toast'
import { useRead } from './useRead'

const none: string[] = [], table = /\.(csv|tsv)$/i, words = /\.(md|markdown|mdx)$/i, page = /\.(html?|svg)$/i, rows = 2000

/** The last file that a model read or changed in a conversation, and the first line it asked for. */
function lastFile(view?: View) {
  for (const {calls} of view?.items.toReversed() ?? []) {
    const call = calls?.findLast(c => (c.kind === 'read' || c.kind === 'edit') && !c.status && c.target)
    if (call) return call
  }
}

/** A file of this computer, to be read, beside the tree of its project. One that is made to be drawn is, with its source one button away.
 * Without a file there is only the tree. */
export function FileView({view, conversation, path, line, to, low, version, commented, add, mention, swap, changes}: {
  view?: View; conversation: string; path: string; line: number; to: number; version: string; commented: Set<string>; add: AddComment
  /** It stands under what is in front. */
  low: boolean
  /** Puts the name of lines in the message. */
  mention: (words: string) => void
  /** Shows another file in the place of this one. */
  swap: (path: string, line?: number, chosen?: boolean) => void
  /** Shows what the conversation did to the file. */
  changes: () => void
}) {
  const read = useRead<FileText>(path && conversationEndpoint(conversation) + '/file?' + new URLSearchParams({path}), version), file = read?.data
  // A line is one of the source. What the person chose is of the file they saw.
  const [chose, choose] = useState({at: '', source: false}), at = path + ':' + line, source = chose.at === at ? chose.source : !!line
  const text = file?.text, whole = text !== undefined && !file!.truncated
  const drawn = file?.drawn !== undefined || whole && (table.test(path) || words.test(path) || page.test(path))

  const box = useRef<HTMLDivElement>(null), tree = useTree(), [wide, setWide] = useState(false), scale = useTextScale()
  useLayoutEffect(() => {
    const sized = new ResizeObserver(([{contentRect}]) => setWide(contentRect.width >= 560 * scale))
    sized.observe(box.current!)
    return () => sized.disconnect()
  }, [scale])
  const beside = !!view && (!path || (tree.shown ?? wide)), covered = beside && !wide
  const uncover = useEffectEvent(() => { if (covered) setTree({shown: undefined}) })
  // Another file than the one it lay over is to be seen.
  useEffect(() => uncover, [path])
  const changed = useRead<{paths: string[]}>(view ? '/api/projects/changed?' + new URLSearchParams({repo: view.folder}) : '', version)?.data?.paths ?? none
  const {here} = useContext(Leads).files ?? {}, repo = view?.folder ?? '', named = view ? inProject(path, repo) : path, folders = named.split(/[\\/]/).slice(0, -1), inside = !!view && !isAbsolute(named)
  useLooking(box, conversation, file && !file.gone && !covered ? named : '', low)
  function pick(path: string, line?: number) {
    follow('')
    if (covered) { setTree({shown: undefined}); box.current!.closest<HTMLElement>('.panel-view')!.focus() }
    swap(path, line)
  }

  // The file that is followed is the one a model went to last, so another that the person opens here is not.
  const [followed, follow] = useState(''), following = !!path && followed === path
  const seen = lastFile(view), shown = useRef({id: 0, at: 0})
  const go = useEffectEvent(() => {
    if (!seen || covered) return
    shown.current = {id: seen.id, at: Date.now()}
    const next = inProject(seen.target, repo)
    if (next === path) return
    follow(next)
    swap(next, seen.first_line, false)
  })
  useEffect(() => {
    if (!following || !seen || seen.id === shown.current.id) return
    const timer = setTimeout(go, Math.max(0, shown.current.at + 500 - Date.now()))
    return () => clearTimeout(timer)
  }, [following, seen?.id])
  function toggleFollow() {
    if (following) return follow('')
    shown.current = {id: 0, at: 0}
    follow(path)
    if (view?.status !== 'working') toast(say('모델이 일하면 읽거나 고치는 파일로 바뀝니다'))
  }
  const stay = () => { if (following) follow('') }

  return <>
    <div className="fbar">
      {view && path && <IconButton name="folders" label={beside ? say('폴더 나무 닫기') : say('폴더 나무')} aria-pressed={beside} onClick={() => beside ? setTree({shown: false}) : findInTree()}/>}
      <span className="crumbs" title={path}>{inside ? folders.map((name, i) => <Fragment key={i}><button type="button" onClick={() => reveal(repo, folders.slice(0, i + 1).join('/'), true)}>{name}</button><i>/</i></Fragment>)
        : folders.length > 0 && <span>{folders.join('/')}/</span>}<b>{path ? base(path) : base(repo)}</b></span>
      {inside && isMarked(changed, named) && <IconButton name="changes" label={say('변경에서 보기')} onClick={changes}/>}
      {drawn && <IconButton name={source ? 'eye' : 'code'} label={source ? say('그려 보기') : say('원문 보기')} onClick={() => choose({at, source: !source})}/>}
      {view && path && <IconButton name="locate" label={following ? say('따라가기 끄기') : say('모델이 보는 파일 따라가기')} aria-pressed={following} onClick={toggleFollow}/>}
      {path && <IconButton name="more" label={say('파일 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, path, [linesForFile(conversation, path, here, line)])}/>}
    </div>
    <div className={['fmain', beside && (wide ? 'beside' : 'over')].filter(Boolean).join(' ')} ref={box}>
      {beside && <FileTree view={view} changed={changed} path={inside ? named : ''} version={version} pick={pick} close={() => { setTree({shown: false}); box.current!.closest<HTMLElement>('.panel-view')!.focus() }}/>}
      <div className="fcont" onWheel={stay} onTouchMove={stay} onPointerDown={stay}>
        {!path && <div className="pbody"><div className="instead"><Icon name="file"/><span className="dim">{say('나무에서 파일을 고르세요')}</span></div></div>}
        {path && !read && <Loading/>}
        {/* Alone it is what the panel shows, so it is scrolled. Over what was read before it is a line, and the file keeps the one place that is scrolled. */}
        {read?.error && <div className={file ? undefined : 'pbody'}><div role="alert" className="interp">{read.error}</div></div>}
        {file && <Contents key={path + (drawn && !source)} conversation={conversation} path={path} file={file} drawn={drawn && !source} changes={changes}>
          <CodeLines path={named} text={text} language={languageOf(path)} hit={{line, to}} commented={commented} add={add} mention={mention} label={path}/>
        </Contents>}
      </div>
    </div>
  </>
}

/** What stands in the place of a file that cannot be shown. */
const Instead = ({mark, name, note, children}: {mark: string; name: string; note?: string; children: ReactNode}) =>
  <div className="pbody"><div className="instead"><Icon name={fileShape(mark)}/><b>{name}</b>{note && <span className="dim">{note}</span>}<div className="row">{children}</div></div></div>

function Contents({conversation, path, file, drawn, changes, children}: {conversation: string; path: string; file: FileText; drawn: boolean; changes: () => void; children: ReactNode}) {
  const url = rawUrl(conversation, path, file.modified), {type = '', text = ''} = file
  const [silent, setSilent] = useState(false), {here} = useContext(Leads).files ?? {}
  if (file.gone) return <Instead mark={path} name={say('파일이 없습니다')}><button type="button" className="btn" onClick={changes}>{say('변경에서 보기')}</button></Instead>
  if (type.startsWith('image/')) return <div className="pbody"><Picture url={url} path={path} bytes={file.size}/></div>
  if (type === 'application/pdf') return <div className="pbody flush"><Pdf url={url} name={base(path)}/></div>
  if (/^(audio|video)\//.test(type) && !silent) {
    // The browser may not know how the sound or the pictures are packed.
    const player = {src: url, controls: true, preload: 'metadata', onError: () => setSilent(true), 'aria-label': base(path)}
    return <div className="pbody"><div className="instead">{type.startsWith('audio/') ? <audio {...player}/> : <video {...player}/>}</div></div>
  }
  if (file.binary || type) return <Instead mark={path} name={base(path)} note={size(file.size)}>
    {here?.programs.includes(/\.(\w+)$/.exec(path)?.[1].toLowerCase() ?? '') && <button type="button" className="btn" onClick={() => openHere(conversation, path, here)}><Icon name="ext"/>{say('기본 프로그램으로 열기')}</button>}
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

function Picture({url, path, bytes}: {url: string; path: string; bytes: number}) {
  const name = base(path)
  const [big, setBig] = useState(false)
  const [dots, setDots] = useState('')
  return <figure className="fpicture"><button type="button" aria-label={say('크게#그림')} title={say('크게#그림')} onClick={() => setBig(true)}>
    <img src={url} alt={name} onLoad={e => setDots(e.currentTarget.naturalWidth + ' × ' + e.currentTarget.naturalHeight)}/></button>
    <figcaption>{[dots, size(bytes)].filter(Boolean).join(' · ')}</figcaption>
    {big && <Viewer images={[{url, name, about: path}]} close={() => setBig(false)}/>}</figure>
}
