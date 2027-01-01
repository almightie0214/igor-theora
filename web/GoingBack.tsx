import { useMemo, useState, type ReactNode } from 'react'
import { conversationEndpoint, errorText, request, statusOf } from './api'
import { FileRow } from './ChangedFile'
import { Counts } from './Changes'
import type { ChangedFile } from './comparison'
import { ask, bringBack, undoName, useAsked, type Undo } from './discard'
import { Icon, type Shape } from './icons'
import { Loading } from './Loading'
import { Modal } from './Modal'
import { filesGo, goBack, lookBack, undoBack, type Back, type Look, type What } from './rewind'
import { hideSecrets } from './Secret'
import { say } from './text'
import { useFileChanges } from './useFileChanges'
import { useRead } from './useRead'

/** What going back does to the project's Git besides the files. */
export interface Moves { moved?: boolean; lost: Commits; back: Commits; /** Branches and tags. */ gone?: string[] }
interface Commits { list?: {id: string; title: string; remote?: boolean}[]; count?: number }

/** The window that shows what going back changes before it is done. It stays when run gives false. */
function Window({title, action, off = false, run, children}: {title: string; action: string; off?: boolean; run: () => Promise<unknown>; children: ReactNode}) {
  const [busy, setBusy] = useState(false), [error, setError] = useState('')
  async function go() {
    setBusy(true)
    setError('')
    try { if (await run() !== false) return ask() } catch (e) { setError(errorText(e)) }
    setBusy(false)
  }
  return <Modal title={title} width="47.5rem" close={() => {if (!busy) ask()}}>
    <div className="goback">{children}</div>
    {error && <p role="alert">{error}</p>}
    <div className="modal-actions"><button type="button" className="btn" disabled={busy} data-autofocus={off || undefined} onClick={() => ask()}>{say('취소')}</button>
      <button type="button" className="btn primary" disabled={busy || off} data-autofocus={!off || undefined} onClick={() => void go()}>{busy ? say('되돌리는 중') : action}</button></div>
  </Modal>
}

const names: Record<What, string> = {both: say('대화와 파일'), talk: say('대화만'), files: say('파일만')}
const Choice = ({of, what, stuck, choose}: {of: What[]; what: What; stuck?: string; choose: (what: What) => void}) => <div className="s-seg" role="group" aria-label={say('무엇을 되돌릴지')}>{of.map(name =>
  <button type="button" key={name} aria-pressed={name === what} disabled={!!stuck && name !== 'talk'} onClick={() => choose(name)}>{names[name]}</button>)}</div>

const Line = ({icon, children}: {icon: Shape; children: ReactNode}) => <li><Icon name={icon}/><span>{children}</span></li>

const uncommented = new Set<string>(), most = 300

/** The commits, branches and files that going back changes. The marked files stand first, each with the note. */
function Changing({conversation, range, files, git, marked, note}: {conversation: string; range: string; files: ChangedFile[]; git?: Moves; marked: ReadonlySet<string>; note: string}) {
  const address = conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range})
  const sorted = useMemo(() => files.toSorted((a, b) => Number(marked.has(b.path)) - Number(marked.has(a.path))), [files, marked])
  const [open, setOpen] = useState(''), known = useFileChanges(address, sorted, path => path === open)
  const [drawn, draw] = useState(most), left = files.length - drawn
  return <>{git && <Commits of={git}/>}
    <p className="going-sum">{files.length ? <>{say('파일 {n}개', {n: files.length})} <Counts of={files}/></> : say('바뀔 파일이 없습니다')}</p>
    {files.length > 0 && <div className="going changed">{sorted.slice(0, drawn).map(file => <FileRow key={file.path} file={file} known={known[file.path]} open={file.path === open} toggle={() => setOpen(file.path === open ? '' : file.path)}
      note={marked.has(file.path) ? note : undefined} conversation={conversation} range={range} address={address} two={false} commented={uncommented}/>)}
      {left > 0 && <button type="button" className="bunch" onClick={() => draw(drawn + most)}><Icon name="down"/>{say('{n}개 더 보기 · 아래에 파일 {left}개가 더 있습니다', {n: Math.min(left, most), left})}</button>}</div>}</>
}

const more = (n: number) => n > 0 && <span className="dim"> {say('외 {n}개', {n})}</span>

function Commits({of: {lost, back, gone}}: {of: Moves}) {
  const listed = ({list = [], count = 0}: Commits) => <>{list.map(({id, title, remote}) => <span key={id}><br/><code>{id.slice(0, 9)}</code> {title}{remote && <span className="dim"> {say('원격에는 남습니다')}</span>}</span>)}
    {count > list.length && <><br/>{more(count - list.length)}</>}</>
  if (!lost.count && !back.count && !gone) return null
  return <ul>{!!back.count && <Line icon="commit">{say('커밋 {n}개가 돌아옵니다', {n: back.count})}{listed(back)}</Line>}
    {!!lost.count && <Line icon="commit">{say('커밋 {n}개가 빠집니다', {n: lost.count})}{listed(lost)}</Line>}
    {gone && <Line icon="branch">{say('없어질 브랜치와 태그')} {gone.map(name => <code key={name}>{name}</code>)}</Line>}</ul>
}

const nothing: ChangedFile[] = []
/** The one window that shows what going back changes, before it is done. */
export function Going() {
  const open = useAsked()
  return !open ? null : 'undo' in open ? <Bringing key={open.conversation + open.undo.n} {...open}/> : <Rewinding key={open.conversation + '/' + open.seq} {...open}/>
}

/** Going back to the start of a turn. */
function Rewinding({conversation, seq, words, again, ...back}: Back & {conversation: string}) {
  const [look, setLook] = useState(back.look), [chosen, choose] = useState(back.what), [late, setLate] = useState(false)
  const {files, git, stuck} = look, goes = filesGo(look)
  // Who asked for the files alone does not get the conversation instead.
  const what = goes || chosen === 'files' ? chosen : 'talk', off = what === 'files' && !goes
  const own = useMemo(() => new Set(files.filter(file => file.other).map(file => file.path)), [files])
  async function run() {
    try { await goBack(conversation, {seq, what, look, again}) } catch (e) {
      if (statusOf(e) !== 409) throw e
      setLook(await lookBack(conversation, seq))
      setLate(true)
      return false
    }
  }
  return <Window title={again ? say('답 다시 받기') : say('‘{words}’ 앞으로 되감기', {words: words.length > 26 ? words.slice(0, 26) + '…' : words})}
    action={again ? say('되감고 다시 받기') : what === 'files' ? say('되돌리기') : say('되감기')} off={off} run={run}>
    {late && <p className="since" role="alert">{say('다른 기기에서 새 말을 보냈습니다. 목록을 다시 읽었으니 보고 한 번 더 누르세요.')}</p>}
    {(goes || stuck) && <Choice of={again ? ['both', 'talk'] : ['both', 'talk', 'files']} what={what} stuck={stuck} choose={choose}/>}
    {stuck && <p>{stuck}</p>}
    {!off && what !== 'talk' && <><h4>{say('되돌리는 것')}</h4>
      <Changing conversation={conversation} range={'since:' + seq} files={files} git={git} marked={own} note={say('직접 고쳤거나 셸이 바꿈')}/></>}
    {!off && <Stays look={look} what={what}/>}
    {!off && (look.working || look.jobs.length > 0) && <><h4>{say('멈추는 것')}</h4>
      <ul>{look.working && <Line icon="stop">{say('하던 일')}</Line>}{look.jobs.map((job, i) => <Line icon="stop" key={i}><code>{hideSecrets(job)}</code></Line>)}</ul></>}
  </Window>
}

/** What going back leaves as it is. */
function Stays({look: {files, kept, shell, mcp, tasks, rules}, what}: {look: Look; what: What}) {
  const left = [
    what === 'talk' && files.length > 0 && <Line icon="file" key="files">{say('파일 {n}개는 지금 그대로 둡니다', {n: files.length})}</Line>,
    what === 'files' && <Line icon="comment" key="talk">{say('말과 답은 그대로 남습니다')}</Line>,
    what !== 'talk' && kept.count > 0 && <Line icon="file" key="kept">{say('Git이 무시하거나, 다른 저장소의 것이거나, 프로젝트 밖에 있는 파일 {n}개는 지금 그대로 둡니다', {n: kept.count})}{kept.first.map((name, i) => <code className="ln" key={i}>{name}</code>)}{more(kept.count - kept.first.length)}</Line>,
    shell.count > 0 && <Line icon="term" key="shell">{say('셸 명령 {n}개가 이 프로젝트의 파일 말고 다른 것을 바꿨으면 그대로 남습니다', {n: shell.count})}{shell.first.map((line, i) => <code className="ln" key={i}>{hideSecrets(line)}</code>)}{more(shell.count - shell.first.length)}</Line>,
    mcp.count > 0 && <Line icon="plug" key="mcp">{say('MCP로 한 일 {n}개', {n: mcp.count})} {mcp.first.map((name, i) => <code key={i}>{name}</code>)}{more(mcp.count - mcp.first.length)}</Line>,
    ...tasks.map(({id, title}) => <Line icon="cube" key={id}>{id} {title} <span className="dim">{say('계속 돕니다')}</span></Line>),
    ...rules.map((rule, i) => <Line icon="shield" key={'rule' + i}>{say('설정에 남는 규칙')} <code>{hideSecrets(rule)}</code></Line>),
  ].filter(Boolean)
  return left.length > 0 && <><h4>{say('그대로 남는 것')}</h4><ul>{left}</ul></>
}

/** Bringing files back that changed since they were taken back, with the row of the conversation that comes back with them. */
function Bringing({conversation, undo, row}: {conversation: string; undo: Undo; row?: number}) {
  const read = useRead<{since: {files?: string[]; moved: boolean}; git: Moves}>(conversationEndpoint(conversation) + '/undo/' + undo.n, 0), {since, git} = read?.data ?? {}, range = 'undo:' + undo.n
  const list = useRead<{files: ChangedFile[]}>(conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range}), 0), files = list?.data?.files ?? nothing
  const changed = useMemo(() => new Set(since?.files), [since]), later = files.filter(file => changed.has(file.path)).length
  const [what, choose] = useState<What>(row ? 'both' : 'files'), error = read?.error || list?.error
  return <Window title={row ? say('되감기 취소') : say('{what} 되살리기', {what: undoName(undo)})} action={what === 'talk' ? say('되감기 취소') : say('되살리기')} run={() => row ? undoBack(conversation, row, undo.n, what) : bringBack(conversation, undo, true)}>
    {row && <Choice of={['both', 'talk']} what={what} choose={choose}/>}
    {error ? <p role="alert">{error}</p> : !read?.data || !list?.data ? <Loading/>
      : what === 'talk' ? <><h4>{say('그대로 남는 것')}</h4><ul><Line icon="file">{say('파일 {n}개는 지금 그대로 둡니다', {n: files.length})}</Line></ul></>
      : <>{(later > 0 || since?.moved) && <p className="since" role="status">{later ? say('되돌린 뒤에 바뀐 파일 {n}개도 그때로 돌아갑니다.', {n: later}) : say('되돌린 뒤에 커밋이나 브랜치가 바뀌었습니다.')} {say('지금 파일은 ‘되돌린 것’에 남습니다.')}</p>}
        <h4>{say('되살리는 것')}</h4>
        <Changing conversation={conversation} range={range} files={files} git={git} marked={changed} note={say('되돌린 뒤에 바뀜')}/></>}
  </Window>
}
