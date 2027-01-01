import { useEffect, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { conversationPath, errorText, projectName, request, taskPath, type Project } from './api'
import { byteSize } from './detail'
import { say } from './text'
import { OpenRow, LineName } from './Setting'
import './space.css'
import { toastFailure } from './Toast'
import { Worktrees } from './WorktreeSpace'

export interface Big { id: string; title: string; repo: string; size: number; worktree?: {files: number; commits: number; at: string; /** Why it cannot be cleared now. */ stays?: string} }
/** shared: what belongs to no one Task. unread: the folders and files that could not be looked at. */
interface Room { size: number; shared?: number; items?: Big[]; unread?: number }
const parts = {chats: say('대화 기록과 첨부'), tasks: say('Task 기록과 작업 사본'), worktrees: say('대화의 작업 사본'), turns: say('되돌리기용 파일 사본'), archive: say('보관본'), rest: say('그 밖에')}
type Part = keyof typeof parts

/** What Theora keeps on the disk, measured while the section is open. The Tasks take the longest, so the others do not wait for them. */
export function Space({projects, archive, go}: {projects: Project[]; archive: (kind: 'task' | 'conversation', id: string) => Promise<void>; go: (address: string) => void}) {
  const [rooms, setRooms] = useState<Partial<Record<Part, Room & {error?: string}>>>({}), [again, setAgain] = useState(0), [open, setOpen] = useState<'chats' | 'tasks' | 'worktrees'>()
  useEffect(() => {
    const controller = new AbortController()
    async function measure(list: Part[]) {
      for (const part of list) {
        const room = await request<Room>('/api/space/' + part, undefined, controller.signal).catch(e => ({size: 0, error: errorText(e)}))
        if (controller.signal.aborted) return
        setRooms(now => ({...now, [part]: room}))
      }
    }
    setRooms({})
    void measure(['chats', 'turns', 'archive', 'rest'])
    void measure(['tasks'])
    void measure(['worktrees'])
    return () => controller.abort()
  }, [again])
  const line = (part: Part) => {
    const room = rooms[part], unread = room?.unread ? say('{n}곳은 읽지 못해 빠졌습니다', {n: room.unread}) : undefined
    const number = <span title={unread}>{room?.error ? <span role="alert">{room.error}</span> : room && (unread ? '≥ ' : '') + byteSize(room.size)}</span>
    if (part !== 'archive' && !room?.items?.length) return <div className="s-row" key={part} title={part === 'rest' ? say('DB, 설정, 기억, 스킬처럼 Theora 폴더에 있는 나머지') : undefined}><LineName name={parts[part]}/><small className="s-end">{number}</small></div>
    return <OpenRow key={part} name={parts[part]} end={number} open={() => part === 'archive' ? go('/archive') : setOpen(part as typeof open)}/>
  }
  const room = open && rooms[open], list = Object.keys(parts) as Part[], all = list.reduce((sum, part) => sum + (rooms[part]?.size ?? 0), 0)
  // The sum is told once every part has been measured.
  const known = list.every(part => rooms[part] && !rooms[part].error)
  return <section className="s-group s-space" data-setting="space"><div className="s-head"><h2>{say('저장 공간')}</h2><small className="s-end">{known && say('모두 {size}', {size: byteSize(all)})}</small></div>
    <div className="space-bar" aria-hidden="true">{list.map(part => !!rooms[part]?.size && <i key={part} style={{flexGrow: rooms[part].size}}/>)}</div>
    {list.map(line)}
    {open === 'worktrees' && room && <Worktrees items={room.items!} projects={projects} go={go} close={changed => { setOpen(undefined); if (changed) setAgain(n => n + 1) }}/>}
    {(open === 'chats' || open === 'tasks') && room && <Largest tasks={open === 'tasks'} room={room} projects={projects} archive={archive} go={go} close={changed => { setOpen(undefined); if (changed) setAgain(n => n + 1) }}/>}
  </section>
}

/** The largest of them, to open or archive. */
function Largest({tasks, room, projects, archive, go, close}: {tasks: boolean; room: Room; projects: Project[]; archive: (kind: 'task' | 'conversation', id: string) => Promise<void>; go: (address: string) => void; close: (changed: boolean) => void}) {
  const [gone, setGone] = useState<string[]>([]), [busy, setBusy] = useState(''), title = tasks ? say('큰 Task') : say('큰 대화')
  async function put({id}: Big) {
    setBusy(id)
    try { await archive(tasks ? 'task' : 'conversation', id); setGone(now => [...now, id]) }
    catch (e) { toastFailure(e) }
    finally { setBusy('') }
  }
  return <Dialog isOpen width="40rem" className="mdlg" aria-label={title} onOpenChange={open => { if (!open) close(!!gone.length) }}>
    <header><h2>{title}</h2></header>
    <div className="mb"><ul className="s-list">{room.items!.filter(i => !gone.includes(i.id)).map(i => <li key={i.id}>
      <span>{tasks && <span className="task-id">{i.id}</span>}<span className="priv">{i.title || i.id}</span><small><span className="priv">{projectName(projects, i.repo)}</span></small></span><span>{byteSize(i.size)}</span>
      <button type="button" className="btn" onClick={() => go(tasks ? taskPath(i.id) : conversationPath(i.id))}>{say('열기')}</button>
      <button type="button" className="btn" disabled={!!busy} onClick={() => void put(i)}>{say('보관')}</button></li>)}</ul>
      {!!room.shared && <p className="dim">{say('프로젝트마다 Task들이 함께 쓰는 저장소 {size}는 목록에 없습니다. Task를 보관하면 줄어듭니다.', {size: byteSize(room.shared)})}</p>}</div>
    <footer><button type="button" className="btn" onClick={() => close(!!gone.length)}>{say('닫기')}</button></footer>
  </Dialog>
}
