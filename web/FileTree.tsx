import { Fragment, useContext, useEffect, useLayoutEffect, useMemo, useRef, useSyncExternalStore, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import type { View } from './conversation'
import { base, fileShape } from './files'
import { Icon, IconButton, type Shape } from './icons'
import { useLongPress } from './menu'
import { asksOut, Leads, linesForFile, linesForFolder, open } from './open'
import { useMade } from './useMade'
import { openMenu } from './PointMenu'
import { hideSecrets } from './Secret'
import { say } from './text'
import { useRead } from './useRead'
import { useFiles } from './useFiles'
import { toast } from './Toast'
import { useSettled } from './useSettled'

/** The tree beside a file, as long as this page lives. */
interface Tree {
  /** Whether the person opened or closed it. Until then it is there when there is room for it. */
  shown?: boolean
  /** The folders that are open, each behind the folder of its project. */
  open: ReadonlySet<string>
  /** What is looked for. */
  words: string
  /** A row to bring into sight, whether the person asked for it, and how often the box over the rows was asked for. */
  to: string; wanted: boolean; asked: number
}
let tree: Tree = {open: new Set(), words: '', to: '', wanted: false, asked: 0}, answered = 0
const told = new Set<() => void>()
const subscribe = (tell: () => void) => { told.add(tell); return () => { told.delete(tell) } }
export function setTree(next: Partial<Tree>) { tree = {...tree, ...next}; told.forEach(tell => tell()) }
export const useTree = () => useSyncExternalStore(subscribe, () => tree)
/** Shows the tree, with its box ready for what to find. */
export const findInTree = () => setTree({shown: true, asked: tree.asked + 1})

/** The folders something is in, from the outermost. */
const foldersOf = (path: string) => path.split('/').slice(0, -1).map((_, i, parts) => parts.slice(0, i + 1).join('/'))
/** Brings a file or a folder of the project into sight, a folder open. */
export function reveal(repo: string, path: string, folder = false) {
  const open = new Set(tree.open)
  for (const dir of foldersOf(folder ? path + '/' : path)) open.add(repo + '/' + dir)
  setTree({open, to: path, wanted: folder, ...folder && {shown: true, words: ''}})
}

/** What is known of paths, seen from each row: a folder has the mark of what is in it. A path that ends with a slash stands for all in it. */
function markedBy(paths: string[]) {
  const rows = new Set(paths.flatMap(path => [path, ...foldersOf(path)])), whole = new Set(paths.filter(path => path.endsWith('/')))
  return (path: string) => rows.has(path) || !!whole.size && foldersOf(path).some(dir => whole.has(dir + '/'))
}

/** Whether a file is among paths, by its own or by that of a folder it is in. */
export const isMarked = (paths: string[], file: string) => paths.some(path => path === file || path.endsWith('/') && file.startsWith(path))

/** One row of a tree. */
export function TreeRow({depth, shape, name, open, on, faint, children, ...press}: {
  depth: number; shape: Shape; name: ReactNode; /** Of a folder. */ open?: boolean; on?: boolean; faint?: boolean; children?: ReactNode
} & Pick<React.ComponentProps<'button'>, 'onClick' | 'onAuxClick' | 'onContextMenu' | 'onPointerDown' | 'onPointerMove' | 'onPointerUp' | 'onPointerCancel' | 'title'> & {'data-path': string}) {
  return <button type="button" className={['ftrow', on && 'cur', faint && 'ign'].filter(Boolean).join(' ')} style={{paddingLeft: 8 + depth * 14}} aria-expanded={open} aria-current={on || undefined}
    onMouseDown={e => { if (e.button === 1) e.preventDefault() }} {...press}>
    {open === undefined ? <i className="turn"/> : <Icon name={open ? 'down' : 'chev'} className="turn"/>}<Icon name={shape}/><span className="ell">{name}</span>{children}</button>
}

/** The arrows go from row to row, and open and close a folder. */
export function treeKeys(e: KeyboardEvent<HTMLElement>) {
  const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('.ftrow, .hitl')], at = rows.indexOf(document.activeElement as HTMLElement), row = rows[at]
  if (e.ctrlKey || e.altKey || e.metaKey || e.nativeEvent.isComposing) return
  if (e.key === 'ArrowDown') rows[Math.min(rows.length - 1, at + 1)]?.focus()
  else if (e.key === 'ArrowUp' && row) (rows[at - 1] ?? e.currentTarget.querySelector('input'))?.focus()
  else if (e.key === 'Enter' && !row) rows[0]?.click()
  else if ((e.key === 'ArrowRight' || e.key === 'ArrowLeft') && row) {
    if (row.getAttribute('aria-expanded') === String(e.key === 'ArrowLeft')) row.click()
    // Out of a folder, to the folder it is in.
    else if (e.key === 'ArrowLeft') rows.find(other => other.dataset.path === row.dataset.path?.split('/').slice(0, -1).join('/'))?.focus()
  } else return
  e.preventDefault()
}

/** Words with what was looked for painted. */
function Marked({text, words}: {text: string; words: string}) {
  const parts = useMemo(() => hideSecrets(text).split(new RegExp('(' + words.replace(/[.*+?^${}()|[\]\\]/g, String.raw`\$&`) + ')', 'i')), [text, words])
  return parts.map((part, i) => i % 2 ? <mark key={i}>{part}</mark> : part)
}

interface Folders { [dir: string]: {entries: {name: string; dir?: boolean; ignored?: boolean}[]; more?: boolean} }
interface Hits { hits: {path: string; line: number; text: string; more?: number}[]; truncated: boolean }

/** The files of the project of a conversation, each folder read when it is opened, and over them a box that finds files by their names and by what is in them. */
export function FileTree({view, changed, path, version, pick, close}: {
  view: View; /** What is not committed. */ changed: string[]; /** The file that is open, as the project names it. */ path: string; version: string
  pick: (path: string, line?: number) => void; close: () => void
}) {
  const {folder: repo} = view, {open: opened, words, to, wanted, asked} = useTree(), leads = useContext(Leads), files = leads.files!
  const box = useRef<HTMLDivElement>(null), input = useRef<HTMLInputElement>(null)
  const isOpen = (dir: string) => opened.has(repo + '/' + dir)
  const dirs = [...opened].filter(at => at.startsWith(repo + '/')).map(at => at.slice(repo.length + 1)).filter(dir => foldersOf(dir).every(isOpen))
  const read = useRead<{folders: Folders}>('/api/projects/tree?' + new URLSearchParams([['repo', repo], ['dir', ''], ...dirs.map(dir => ['dir', dir])]), version)
  // What was read stays while a folder that was just opened is read too.
  const last = useRef<Folders>({})
  if (read?.data) last.current = read.data.folders
  const folders = last.current
  const overview = useMade(view)
  const isChanged = useMemo(() => markedBy(changed), [changed]), isMade = useMemo(() => markedBy(overview?.data?.made.flatMap(made => made.kind === 'file' ? made.name : []) ?? []), [overview?.data])
  useEffect(() => { if (path) reveal(repo, path) }, [repo, path])
  useLayoutEffect(() => {
    const row = to && [...box.current!.querySelectorAll<HTMLElement>('.ftrow')].find(row => row.dataset.path === to)
    if (row) row.scrollIntoView({block: 'nearest'})
    else if (to && wanted && read?.data) toast(say('폴더를 찾을 수 없습니다') + ' · ' + to)
    else return
    setTree({to: ''})
  }, [to, wanted, folders, read?.data])
  useEffect(() => {
    if (asked === answered) return
    answered = asked
    input.current!.focus()
    input.current!.select()
  }, [asked])

  function menu(row: HTMLElement, x: number, y: number) {
    const {path = '', line, dir} = row.dataset
    openMenu(path, {x, y}, dir ? [linesForFolder(files, path)]
      : [[{name: say('새 패널 탭으로'), icon: 'panel', run: () => files.open(path, Number(line) || 0)}], linesForFile(view.id, path, files.here, Number(line) || 0)])
  }
  const press = useLongPress<HTMLButtonElement>(menu)
  const holds = {onContextMenu: press.contextMenu, onPointerDown: press.start, onPointerMove: press.move, onPointerUp: press.cancel, onPointerCancel: press.cancel}
  /** What a press on a file does: it takes the place of the one that is open, or opens beside it with the middle button. */
  const opens = (path: string, line?: number) => ({'data-path': path, 'data-line': line, ...holds,
    onClick: (e: MouseEvent) => {
      if (press.suppressClick.current) press.suppressClick.current = false
      else if (asksOut(e)) open({kind: 'file', path, line}, leads, true)
      else pick(path, line)
    }, onAuxClick: (e: MouseEvent) => { if (e.button === 1) files.open(path, line) }})
  function toggle(dir: string) {
    if (press.suppressClick.current) { press.suppressClick.current = false; return }
    const next = new Set(opened), at = repo + '/' + dir
    if (!next.delete(at)) next.add(at)
    setTree({open: next})
  }
  const rowsIn = (dir: string, depth: number): ReactNode => folders[dir] && <>{folders[dir].entries.map(entry => {
    const at = dir ? dir + '/' + entry.name : entry.name, open = entry.dir && isOpen(at), made = isMade(at)
    const dot = (made || isChanged(at)) && <i className={made ? 'fdot new' : 'fdot'} title={made ? say('이 대화에서 새로 생김') : say('커밋 안 한 변경')}/>
    return entry.dir ? <Fragment key={at}><TreeRow depth={depth} shape={open ? 'openf' : 'folder'} name={entry.name} open={open} faint={entry.ignored} {...holds} data-path={at} {...{'data-dir': '1'}} onClick={() => toggle(at)}>{dot}</TreeRow>
      {open && rowsIn(at, depth + 1)}</Fragment>
      : <TreeRow key={at} depth={depth} shape={fileShape(entry.name)} name={entry.name} on={at === path} faint={entry.ignored} {...opens(at)}>{dot}</TreeRow>
  })}{folders[dir].more && <p className="dim">{say('앞 {n}개까지 보입니다', {n: folders[dir].entries.length.toLocaleString()})}</p>}</>

  return <div className="tree" ref={box} onKeyDown={e => {
    if (e.key !== 'Escape') return treeKeys(e)
    e.preventDefault()
    e.stopPropagation()
    if (words) setTree({words: ''}); else close()
  }}>
    <label className="treefind"><Icon name="search"/><input ref={input} value={words} onChange={e => setTree({words: e.target.value})} placeholder={say('이름이나 내용으로 찾기')} aria-label={say('이름이나 내용으로 찾기')} spellCheck={false}/>
      {words && <IconButton name="close" label={say('지우기#검색어')} onClick={() => { setTree({words: ''}); input.current!.focus() }}/>}</label>
    <div className="tlist">{words.trim() ? <Found repo={repo} words={words.trim()} opens={opens}/> : rowsIn('', 0)}
      {read?.error && <div role="alert" className="interp">{read.error}</div>}</div>
  </div>
}

/** The files whose names have the words, and the lines that do. */
function Found({repo, words, opens}: {repo: string; words: string; opens: (path: string, line?: number) => {'data-path': string; 'data-line'?: number; onClick: (e: MouseEvent) => void}}) {
  const stopped = useSettled(words, 300)
  const names = useFiles(repo, words), files = names?.data?.files.filter(file => !file.dir).slice(0, 20) ?? []
  const read = useRead<Hits>(stopped.length > 1 ? '/api/projects/search?' + new URLSearchParams({repo, q: stopped}) : '', 0), {hits = [], truncated} = read?.data ?? {}
  const busy = stopped !== words || !names || words.length > 1 && !read, count = hits.reduce((n, hit) => n + 1 + (hit.more ?? 0), 0)
  return <>
    {files.map(({path}) => <TreeRow key={path} depth={0} shape={fileShape(path)} name={<Marked text={base(path)} words={words}/>} title={path} {...opens(path)}><small>{path.split('/').slice(0, -1).join('/')}</small></TreeRow>)}
    {hits.length > 0 && <h4>{truncated ? say('내용 {n}곳 넘음', {n: count}) : say('내용 {n}곳', {n: count})}</h4>}
    {hits.map((hit, i) => <Fragment key={hit.path + ':' + hit.line}>
      {hit.path !== hits[i - 1]?.path && <div className="hitf" title={hit.path}>{hit.path}</div>}
      <button type="button" className="hitl" onMouseDown={e => { if (e.button === 1) e.preventDefault() }} {...opens(hit.path, hit.line)}><b>{hit.line}</b><span><Marked text={hit.text.trim()} words={stopped}/></span></button>
      {!!hit.more && <div className="hitf dim">{say('이 파일에 {n}곳 더', {n: hit.more})}</div>}
    </Fragment>)}
    {busy ? <p className="dim">{say('찾는 중')}</p> : !files.length && !hits.length && !read?.error && <p className="dim">{say('찾은 것이 없습니다')}</p>}
    {(names?.error || read?.error) && <div role="alert" className="interp">{names?.error || read?.error}</div>}
  </>
}
