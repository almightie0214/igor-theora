import { useMemo, useState, type ReactNode } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { FileRow } from './ChangedFile'
import { Counts } from './Changes'
import type { ChangedFile } from './comparison'
import { askToBring, bringBack, undoName, useAsked, type Asked } from './discard'
import { Icon, type Shape } from './icons'
import { Loading } from './Loading'
import { Modal } from './Modal'
import { say } from './text'
import { useFileChanges } from './useFileChanges'
import { useRead } from './useRead'

/** What going back does to the project's Git besides the files. */
export interface Moves { moved?: boolean; lost: Commits; back: Commits; /** Branches and tags. */ gone?: string[] }
interface Commits { list?: {id: string; title: string; remote?: boolean}[]; count?: number }

/** The window that shows what going back changes before it is done. */
export function GoingBack({title, action, run, close, children}: {title: string; action: string; run: () => Promise<unknown>; close: () => void; children: ReactNode}) {
  const [busy, setBusy] = useState(false), [error, setError] = useState('')
  async function go() {
    setBusy(true)
    setError('')
    try { await run(); close() } catch (e) { setError(errorText(e)); setBusy(false) }
  }
  return <Modal title={title} width={760} close={() => {if (!busy) close()}}>
    <div className="goback">{children}</div>
    {error && <p role="alert">{error}</p>}
    <div className="modal-actions"><button type="button" className="btn" disabled={busy} onClick={close}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={busy} data-autofocus onClick={() => void go()}>{busy ? say('되돌리는 중') : action}</button></div>
  </Modal>
}

export const What = ({icon, children}: {icon: Shape; children: ReactNode}) => <li><Icon name={icon}/><span>{children}</span></li>

const none: ChangedFile[] = [], uncommented = new Set<string>()
export const useChanged = (conversation: string, range: string) => useRead<{files: ChangedFile[]}>(range && conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range}), 0)

/** The commits, branches and files that going back changes. The marked files stand first, each with the note. */
export function Changing({conversation, range, git, marked, note}: {conversation: string; range: string; git?: Moves; marked?: ReadonlySet<string>; note?: string}) {
  const read = useChanged(conversation, range), address = conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range})
  const files = useMemo(() => (read?.data?.files ?? none).toSorted((a, b) => Number(!!marked?.has(b.path)) - Number(!!marked?.has(a.path))), [read?.data, marked])
  const [open, setOpen] = useState(''), known = useFileChanges(address, files, path => path === open)
  if (!read) return <Loading/>
  if (read.error) return <p role="alert">{read.error}</p>
  return <>{git && <Commits of={git}/>}
    <p className="going-sum">{files.length ? <>{say('파일 {n}개', {n: files.length})} <Counts of={files}/></> : say('바뀔 파일이 없습니다')}</p>
    {files.length > 0 && <div className="going changed">{files.map(file => <FileRow key={file.path} file={file} known={known[file.path]} open={file.path === open} toggle={() => setOpen(file.path === open ? '' : file.path)}
      note={marked?.has(file.path) ? note : undefined} conversation={conversation} range={range} address={address} two={false} commented={uncommented}/>)}</div>}</>
}

function Commits({of: {lost, back, gone}}: {of: Moves}) {
  const listed = ({list = [], count = 0}: Commits) => <>{list.map(({id, title, remote}) => <span key={id}><br/><code>{id.slice(0, 9)}</code> {title}{remote && <span className="dim"> {say('원격에는 남습니다')}</span>}</span>)}
    {count > list.length && <><br/><span className="dim">{say('외 {n}개', {n: count - list.length})}</span></>}</>
  if (!lost.count && !back.count && !gone) return null
  return <ul>{!!back.count && <What icon="commit">{say('커밋 {n}개가 돌아옵니다', {n: back.count})}{listed(back)}</What>}
    {!!lost.count && <What icon="commit">{say('커밋 {n}개가 빠집니다', {n: lost.count})}{listed(lost)}</What>}
    {gone && <What icon="branch">{say('없어질 브랜치와 태그')} {gone.map(name => <code key={name}>{name}</code>)}</What>}</ul>
}

/** The one window that shows what bringing files back changes, when they changed since they were taken back. */
export function BringBack() {
  const open = useAsked()
  return open && <Bringing key={open.conversation + open.undo.n} {...open}/>
}
function Bringing({conversation, undo}: Asked) {
  const read = useRead<{since: {files?: string[]; moved: boolean}; git: Moves}>(conversationEndpoint(conversation) + '/undo/' + undo.n, 0), {since, git} = read?.data ?? {}
  const files = useChanged(conversation, 'undo:' + undo.n)?.data?.files, changed = useMemo(() => new Set(since?.files), [since])
  const later = files?.filter(file => changed.has(file.path)).length
  return <GoingBack title={say('{what} 되살리기', {what: undoName(undo)})} action={say('되살리기')} close={() => askToBring()} run={() => bringBack(conversation, undo, true)}>
    {read?.error && <p role="alert">{read.error}</p>}
    {(!!later || since?.moved) && <p className="since" role="status">{later ? say('되돌린 뒤에 바뀐 파일 {n}개도 그때로 돌아갑니다.', {n: later}) : say('되돌린 뒤에 커밋이나 브랜치가 바뀌었습니다.')} {say('지금 파일은 ‘되돌린 것’에 남습니다.')}</p>}
    <h4>{say('되살리는 것')}</h4>
    <Changing conversation={conversation} range={'undo:' + undo.n} git={git} marked={changed} note={say('되돌린 뒤에 바뀜')}/>
  </GoingBack>
}
