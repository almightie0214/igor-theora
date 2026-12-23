import { Fragment, useMemo, useState } from 'react'
import { taskEndpoint } from './api'
import { patchLines } from './comparison'
import { Icon, IconButton } from './icons'
import { rowTime } from './detail'
import { useRead } from './useRead'
import { Loading } from './Loading'
import { copyPath } from './open'
import { say } from './text'

type Counted = { at?: string; path: string; added: number | null; deleted: number | null; large?: boolean }
type Comparison = { base: string; end: string; files: Counted[] }
type Patch = { patch: string; truncated: boolean }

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

/** How many lines came and went in files, if any of them has lines. */
export const Counts = ({of}: {of: Counted[]}) => of.some(f => f.added !== null) && <><span className="plus">+{of.reduce((n, f) => n + (f.added ?? 0), 0)}</span> <span className="minus">−{of.reduce((n, f) => n + (f.deleted ?? 0), 0)}</span></>
export const totals = (files: Counted[]) => <>{say('파일 {n}개', {n: files.length})}{' · '}<Counts of={files}/></>

/** What a Task, or one step of it, changed. */
export function Changes({ task, piece, version }: { task: string; piece: string; version: string }) {
  const path = taskEndpoint(task) + '/diff' + (piece ? '?' + new URLSearchParams({piece}) : '')
  const read = useRead<Comparison>(path, version), {base, end, files = []} = read?.data ?? {}
  return <>{!read && <Loading/>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {base && end && <Fragment key={base + ':' + end}>
      <div className="dim diff-summary"><span className="mono" title={base}>{base.slice(0, 7)}</span> → <span className="mono" title={end}>{end.slice(0, 7)}</span> · {totals(files)}</div>
      {files.map(f => <TaskFile key={f.path} task={task} path={path} file={f}/>)}</Fragment>}</>
}

function TaskFile({task, path, file: f}: {task: string; path: string; file: Counted}) {
  const [open, setOpen] = useState(false)
  return <><div className="dfile"><button aria-expanded={open} title={f.path} onClick={() => setOpen(!open)}><Icon name={open ? 'down' : 'chev'}/><span className="p">{f.path}</span>
    {f.at && <time dateTime={f.at} title={f.at}>{rowTime(f.at)}</time>}
    {f.large ? <span className="dim">{say('2MB 넘음')}</span> : f.added === null ? <span className="dim">{say('이진')}</span> : <Counts of={[f]}/>}</button>
    {open && <IconButton name="copy" label={say('경로 복사')} onClick={() => void copyPath(taskEndpoint(task), f.path)}/>}</div>
    {open && <TaskPatch path={path + (path.includes('?') ? '&' : '?') + new URLSearchParams({file: f.path})} file={f.path}/>}</>
}
