import { Fragment, useEffect, useMemo, useState, type ReactNode } from 'react'
import { conversationEndpoint, taskEndpoint } from './api'
import { CodeLines, type AddComment, type CodeLine, type LineHit } from './Code'
import { languageOf } from './colours'
import { Icon, IconButton } from './icons'
import { rowTime, timeOf } from './detail'
import { useRead } from './useRead'
import type { TurnStart } from './conversation'
import { useMenu } from './menu'
import { Loading } from './Loading'
import { copyPath } from './open'
import { say } from './text'

type Counts = { at?: string; path: string; added: number | null; deleted: number | null; large?: boolean }
type Comparison = { base: string; end: string; files: Counts[] }
type Patch = { patch: string; truncated: boolean }

// A deleted line keeps its old number; the others take the new one. A hunk that names no line leaves them without.
export function patchLines(patch: string): CodeLine[] {
  const lines: CodeLine[] = []
  let old = 0, next = 0, inHunk = false
  for (const line of patch.replace(/\n$/, '').split('\n')) {
    const start = /^@@(?: -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@.*)?$/.exec(line)
    if (start) {
      old = Number(start[1]); next = Number(start[2]); inHunk = true
      lines.push({n: 0, kind: 'h', text: line})
    } else if (inHunk && [' ', '-', '+'].includes(line[0])) {
      const kind = line[0] === '+' ? 'a' : line[0] === '-' ? 'd' : ''
      lines.push({n: kind === 'd' ? old : next, kind, text: line.slice(1)})
      if (kind !== 'a') old++
      if (kind !== 'd') next++
    } else lines.push({n: 0, kind: 'h', text: line})
  }
  return lines
}

// Group adjacent lines so a large added file does not create a DOM node per line.
function TaskPatch({ path, file }: { path: string; file: string }) {
  const snap = useRead<Patch>(path, 0)
  const patch = snap?.data?.patch
  const blocks = useMemo(() => {
    const groups: { kind: string; numbers: string[]; signs: string[]; lines: string[] }[] = []
    for (const l of patch ? patchLines(patch) : []) {
      const kind = l.kind === '' ? 'context-line' : l.kind
      let group = groups.at(-1)
      if (!group || group.kind !== kind) groups.push(group = {kind, numbers: [], signs: [], lines: []})
      group.lines.push(l.text); group.numbers.push(l.kind === 'h' ? '' : String(l.n))
      group.signs.push({a: '+', d: '-', h: '', '': ' '}[l.kind])
    }
    return groups
  }, [patch])
  return <>{!snap && <Loading/>}{snap?.error && <div role="alert" className="interp">{snap.error}</div>}
    {!!blocks.length && <div className="hunk" role="region" aria-label={say('{file} 변경', {file})}>{blocks.map((b, i) =>
      <div className={b.kind} key={i}>{b.kind !== 'h' && <><span className="n">{b.numbers.join('\n')}</span><span>{b.signs.join('\n')}</span></>}
        <span>{b.lines.join('\n')}</span></div>)}</div>}
    {snap?.data?.truncated && <div className="dim">{say('256KB에서 자름')}</div>}</>
}

export const totals = (files: Counts[]) => <>{say('파일 {n}개', {n: files.length})}{' · '}<span className="plus">+{files.reduce((n, f) => n + (f.added ?? 0), 0)}</span> <span
  className="minus">−{files.reduce((n, f) => n + (f.deleted ?? 0), 0)}</span></>

function Files({ files, summary, open: initial = '', patch, actions }: {
  files: Counts[]; summary?: ReactNode; open?: string; patch: (file: string) => ReactNode; actions: (file: string, open: boolean) => ReactNode
}) {
  const [file, setFile] = useState(initial)
  useEffect(() => { if (initial) setFile(initial) }, [initial])
  return <>{summary && <div className="dim diff-summary">{summary} · {totals(files)}</div>}
    {files.map(f => {
      const open = file === f.path
      return <Fragment key={f.path}><div className="dfile"><button aria-expanded={open} title={f.path}
        onClick={() => setFile(open ? '' : f.path)}><Icon name={open ? 'down' : 'chev'}/><span className="p">{f.path}</span>
        {f.at && <time dateTime={f.at} title={f.at}>{rowTime(f.at)}</time>}
        {f.large ? <span className="dim">{say('2MB 넘음')}</span> : f.added === null ? <span className="dim">{say('이진')}</span> : <><span className="plus">+{f.added}</span><span className="minus">−{f.deleted}</span></>}</button>
        {actions(f.path, open)}</div>
        {open && patch(f.path)}</Fragment>
    })}
    </>
}

export function Changes({ task, piece, version }: { task: string; piece: string; version: string }) {
  const path = taskEndpoint(task) + '/diff' + (piece ? '?' + new URLSearchParams({piece}) : '')
  const read = useRead<Comparison>(path, version)
  const diff = read?.data
  return <>{!read && <Loading/>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {diff?.base && diff.end && <Files key={diff.base + ':' + diff.end} files={diff.files}
      summary={<><span className="mono" title={diff.base}>{diff.base.slice(0, 7)}</span> → <span className="mono" title={diff.end}>{diff.end.slice(0, 7)}</span></>}
      patch={file => <TaskPatch path={path + (path.includes('?') ? '&' : '?') + new URLSearchParams({file})} file={file}/>}
      actions={(file, open) => open && <IconButton name="copy" label={say('경로 복사')} onClick={() => void copyPath(taskEndpoint(task), file)}/>}/>}</>
}

export type TurnDiff = { from: number; to: number; files?: Counts[] }

function ConversationPatch({ path, file, turn, version, hit, commented, add, mention }: {
  path: string; file: string; turn: string; version: string; hit?: LineHit; commented: Set<string>; add: AddComment; mention: (words: string) => void
}) {
  const read = useRead<Patch>(path + '&' + new URLSearchParams({file}), version)
  const lines = useMemo(() => read?.data?.patch ? patchLines(read.data.patch) : [], [read?.data?.patch])
  return <>{!read && <Loading/>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {!!lines.length && <CodeLines path={file} turn={turn} lines={lines} language={languageOf(file)} hit={hit} commented={commented} add={add} mention={mention} label={say('{file} 변경', {file})}/>}
    {read?.data?.truncated && <div className="dim">{say('256KB에서 자름')}</div>}</>
}

/** What this conversation changed: one turn (its start → the next turn's start) or the whole conversation (first turn's start → now). */
export function ConversationChanges({ conversation, turns, turn, file, hit, version, choose, openFile, commented, add, mention }: {
  conversation: string; turns: TurnStart[]; turn: string; file: string; hit?: LineHit; version: string
  choose: (turn: string) => void; openFile: (path: string) => void; commented: Set<string>; add: AddComment; mention: (words: string) => void
}) {
  const path = conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({turn})
  const read = useRead<TurnDiff>(path, version)
  const diff = read?.data
  const {show: menu, setShow: setMenu, box: picker, onKeyDown} = useMenu()
  const name = (t: string | number) => t === 'all' ? say('대화 전체') : say('턴 {t}', {t})
  const span = !diff ? '' : turn === 'all' ? say('첫 턴 시작 전 → 지금') : diff.to ? say('{from} 시작 전 → {to} 시작 전', {from: name(diff.from), to: name(diff.to)}) : say('{from} 시작 전 → 지금', {from: name(diff.from)})
  return <>
    <div className="subbar" ref={picker} onKeyDown={onKeyDown}>
      <button className="qbtn" aria-haspopup="menu" aria-expanded={menu} title={say('턴 고르기')} aria-label={say('턴 고르기: {name}', {name: name(turn)})} onClick={() => setMenu(!menu)}>{name(turn)}</button>
      {diff?.files && <span className="dim">{span} · {totals(diff.files)}</span>}
      {menu && <div className="menu on card turn-menu" role="menu" aria-label={say('턴')}>{[{seq: 'all', at: ''}, ...[...turns].reverse()].map(t =>
        <button key={t.seq} role="menuitem" aria-current={String(t.seq) === turn || undefined} onClick={() => { setMenu(false); choose(String(t.seq)) }}>
          {name(t.seq)}{t.at && <span className="r">{timeOf(t.at)}</span>}</button>)}</div>}
    </div>
    <div className="pbody">
      {!read && <Loading/>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
      {diff?.files && <Files key={turn} files={diff.files} open={file}
        patch={f => <ConversationPatch path={path} file={f} turn={turn} version={version} hit={f === file ? hit : undefined} commented={commented} add={add} mention={mention}/>}
        actions={f => <IconButton name="file" label={say('파일 보기')} className="ib-sm" onClick={() => openFile(f)}/>}/>}
    </div></>
}
