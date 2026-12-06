import { Fragment, useMemo, useState } from 'react'
import { taskEndpoint } from './api'
import { Icon, IconButton } from './icons'
import { useRead } from './useRead'

type Counts = { path: string; added: number | null; deleted: number | null }
type Comparison = { base: string; end: string; files: Counts[] }

// Group adjacent lines so a large added file does not create a DOM node per line.
function patchBlocks(patch: string) {
  const groups: { kind: string; numbers: string[]; signs: string[]; lines: string[] }[] = []
  let old = 0, next = 0, inHunk = false
  for (const line of patch.replace(/\n$/, '').split('\n')) {
    const start = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line)
    let kind = 'h', number = '', sign = '', content = line
    if (start) {
      old = Number(start[1]); next = Number(start[2]); inHunk = true
    } else if (inHunk && [' ', '-', '+'].includes(line[0])) {
      sign = line[0]; content = line.slice(1)
      kind = sign === '+' ? 'a' : sign === '-' ? 'd' : 'context-line'
      number = String(sign === '-' ? old : next)
      if (sign !== '+') old++
      if (sign !== '-') next++
    }
    let group = groups.at(-1)
    if (!group || group.kind !== kind) {
      group = {kind, numbers: [], signs: [], lines: []}
      groups.push(group)
    }
    group.lines.push(content); group.numbers.push(number); group.signs.push(sign)
  }
  return groups
}

function Patch({ path, file }: { path: string; file: string }) {
  const snap = useRead<{patch: string; truncated: boolean}>(path, 0)
  const patch = snap?.data?.patch
  const blocks = useMemo(() => patch ? patchBlocks(patch) : [], [patch])
  return <>{!snap && <div className="dim" role="status">읽는 중…</div>}{snap?.error && <div role="alert" className="interp">{snap.error}</div>}
    {!!blocks.length && <div className="hunk" role="region" aria-label={file + ' 변경'}>{blocks.map((b, i) =>
      <div className={b.kind} key={i}>{b.kind !== 'h' && <><span className="n">{b.numbers.join('\n')}</span><span>{b.signs.join('\n')}</span></>}
        <span>{b.lines.join('\n')}</span></div>)}</div>}
    {snap?.data?.truncated && <div className="dim">256KB에서 자름</div>}</>
}

function Files({ diff, path }: { diff: Comparison; path: string }) {
  const [file, setFile] = useState('')
  const [error, setError] = useState('')
  const plus = diff.files.reduce((n, f) => n + (f.added ?? 0), 0)
  const minus = diff.files.reduce((n, f) => n + (f.deleted ?? 0), 0)
  return <><div className="dim diff-summary">base <span className="mono" title={diff.base}>{diff.base.slice(0, 7)}</span> → <span
    className="mono" title={diff.end}>{diff.end.slice(0, 7)}</span> · 파일 {diff.files.length} · <span className="plus">+{plus}</span> <span className="minus">−{minus}</span></div>
    {diff.files.map(f => {
      const open = file === f.path
      return <Fragment key={f.path}><div className="dfile"><button aria-expanded={open} title={f.path}
        onClick={() => { setFile(open ? '' : f.path); setError('') }}><Icon name={open ? 'down' : 'chev'}/><span className="p">{f.path}</span>
        {f.added === null ? <span className="dim">이진</span> : <><span className="plus">+{f.added}</span><span className="minus">−{f.deleted}</span></>}</button>
        {open && <IconButton name="copy" label="경로 복사" onClick={async () => {
          try { await navigator.clipboard.writeText(f.path); setError('') } catch (e) { setError(String(e)) }
        }}/>}</div>
        {open && <>{error && <div className="dim" role="alert">{error}</div>}
          <Patch path={path + (path.includes('?') ? '&' : '?') + new URLSearchParams({file})} file={file}/></>}</Fragment>
    })}
    {!!diff.files.length && <div className="dim diff-note">원문은 누를 때 파일 단위로 읽는다.</div>}</>
}

export function Changes({ task, piece, version }: { task: string; piece: string; version: string }) {
  const path = taskEndpoint(task) + '/diff' + (piece ? '?' + new URLSearchParams({piece}) : '')
  const read = useRead<Comparison>(path, version)
  const diff = read?.data
  return <>{!read && <div role="status" className="dim">읽는 중…</div>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {diff && (diff.base && diff.end ? <Files key={diff.base + ':' + diff.end} diff={diff} path={path}/> :
      <div className="dim">아직 비교할 스냅샷 없음</div>)}</>
}
