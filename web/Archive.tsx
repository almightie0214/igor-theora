import { useState } from 'react'
import { conversationPath, projectName, request, taskPath, type Project } from './api'
import './archive.css'
import { ago } from './detail'
import { Erase, type Named } from './Erase'
import { Icon, IconButton } from './icons'
import { usePreferences } from './preferences'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

interface Archived extends Named { project: string; kind: 'task' | 'conversation'; archived_at: string; /** Files that were not committed in its worktree. */ changes?: number }

/** Archives these conversations and Tasks, or brings them back. One at work or waiting for an answer stays where it is. */
export const moveArchive = (to: 'in' | 'out', ids: string[]) => request<{done: string[]; sides: number; error?: string}>(to === 'in' ? '/api/archives' : '/api/archives/restore', {ids})
/** What goes with archived conversations: their questions on the side are not kept. */
export const withSides = (told: string, sides: number) => sides ? told + ' · ' + say('곁질문 {n}개는 지웁니다', {n: sides}) : told
export const eraseArchived = (ids: string[]) => request('/api/archives/delete', {ids})

/** What was archived, the last first. Opening one brings it back. */
export function Archive({project, projects, version, navigate, refresh}: {project: string; projects: Project[]; version: number; navigate: (path: string) => void; refresh: () => void}) {
  const read = useRead<Archived[]>('/api/archives', version)
  const [title, setTitle] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [erasing, setErasing] = useState<Archived[]>()
  const items = (read?.data ?? []).filter(i => (!project || i.project === project) && i.title.toLowerCase().includes(title.trim().toLowerCase()))
    .sort((a, b) => b.archived_at.localeCompare(a.archived_at))
  // What the filter hides is not deleted unseen.
  const chosen = items.filter(i => picked.includes(i.id))
  const {delete_after: days} = usePreferences()
  const left = (at: string) => Math.max(1, days - Math.floor((Date.now() - Date.parse(at)) / 864e5))
  async function restore(ids: string[]) {
    const {done, error} = await moveArchive('out', ids)
    refresh()
    if (error) return toastFailure(error)
    toast(say('{n}개를 되살렸습니다', {n: done.length}), async () => {
      const {error} = await moveArchive('in', done)
      refresh()
      if (error) toastFailure(error)
    })
  }
  return <div className="archive"><div>
    <div className="abar"><Icon name="search"/><input value={title} placeholder={say('제목으로 거르기')} aria-label={say('제목으로 거르기')} autoComplete="off" onChange={e => setTitle(e.target.value)}/>
      {chosen.length > 0 && <><b>{say('{n}개', {n: chosen.length})}</b>
        <button type="button" className="btn" onClick={() => void restore(chosen.map(i => i.id)).catch(toastFailure)}><Icon name="undo"/>{say('되살리기')}</button>
        <button type="button" className="btn" onClick={() => setErasing(chosen)}><Icon name="trash"/>{say('지우기')}</button></>}</div>
    {read?.error && <p className="banner err" role="alert">{read.error}</p>}
    {items.map(i => <div key={i.id} className={'arow' + (picked.includes(i.id) ? ' picked' : '')}>
      <input type="checkbox" checked={picked.includes(i.id)} aria-label={i.title || i.id} onChange={e => setPicked(e.target.checked ? [...picked, i.id] : picked.filter(id => id !== i.id))}/>
      <button type="button" className="go" onClick={() => navigate(i.kind === 'task' ? taskPath(i.id) : conversationPath(i.id))}>{i.kind === 'task' && <><span className="task-id">{i.id}</span> </>}<span className="priv">{i.title || i.id}</span></button>
      <span className="aproj"><span className="priv">{projectName(projects, i.project)}</span></span>
      <span className="awhen">{say('{when} 보관', {when: ago(i.archived_at)})}</span>
      {days > 0 && <span className="awhen">{say('{n}일 뒤 지움', {n: left(i.archived_at)})}</span>}
      <IconButton name="undo" label={say('되살리기')} onClick={() => void restore([i.id]).catch(toastFailure)}/>
      <IconButton name="trash" label={say('지우기')} onClick={() => setErasing([i])}/>
    </div>)}
    {read?.data && !items.length && <p className="dim">{say('조건에 맞는 대화가 없습니다')}</p>}
    {erasing && <Erase items={erasing} changes={erasing.reduce((n, i) => n + (i.changes ?? 0), 0)} close={() => setErasing(undefined)} erase={async () => {
      try { await eraseArchived(erasing.map(i => i.id)) }
      finally { refresh() }
    }}/>}
  </div></div>
}
