import { Fragment, type ReactNode } from 'react'
import type { Task } from './api'
import { taskDot, type View } from './conversation'
import { Icon } from './icons'
import { useMenu } from './menu'
import { say } from './text'

/** What the panel can show for this conversation. key: agents, changes, canvas, terminal, todos, task:<id>, file:<path> or visual:<id>. */
export interface PanelChoice { key: string; label: ReactNode; name: string; count?: number }

const viewNames = {agents: say('관계도'), changes: say('변경'), canvas: say('캔버스'), terminal: say('터미널'), todos: say('할 일')}
const viewIcons = {agents: 'graph', changes: 'changes', canvas: 'canvas', terminal: 'term', todos: 'todo'} as const
export const viewChoice = (key: keyof typeof viewNames, count?: number): PanelChoice =>
  ({key, count, name: viewNames[key], label: <><Icon name={viewIcons[key]}/><span className="tt">{viewNames[key]}</span></>})
export const taskChoice = (t: Task): PanelChoice =>
  ({key: 'task:' + t.id, name: t.id + ' ' + t.title, label: <><i className={'dot ' + taskDot(t)}/><span className="id">{t.id}</span><span className="tt">{t.title}</span></>})
export const fileChoice = (path: string): PanelChoice =>
  ({key: 'file:' + path, name: path, label: <><Icon name="file"/><span className="tt mono">{path}</span></>})

export const visualChoice = (v: {id: number; title: string}): PanelChoice =>
  ({key: 'visual:' + v.id, name: v.title, label: <><Icon name="expand"/><span className="tt">{v.title}</span></>})

/** The picker, quick bar, slash commands and palette offer the same conversation views. */
export function conversationViews(conv: string, view?: View) {
  if (!conv) return []
  const views = [viewChoice('agents')]
  if (view?.turns.length) views.push(viewChoice('changes', view.turns.length))
  if (view?.canvas.frames) views.push(viewChoice('canvas', view.canvas.frames))
  views.push(viewChoice('terminal'))
  if (view?.todos.length) views.push(viewChoice('todos', view.todos.filter(t => t.status !== 'done').length))
  return views
}

export function PanelQuick({views, current, choose}: {views: PanelChoice[]; current: string; choose: (key: string) => void}) {
  return <nav role="navigation" aria-label={say('패널 빠른 전환')} className="panel-quick">
    {views.map(v => <button key={v.key} className="ptab" aria-current={v.key === current ? 'page' : undefined}
      onClick={() => {if (v.key !== current) choose(v.key)}}>{v.label}{!!v.count && <span className="badge">{v.count}</span>}</button>)}
  </nav>
}

export function ViewPicker({current, groups, choose}: {current: PanelChoice; groups: PanelChoice[][]; choose: (key: string) => void}) {
  const {show, setShow, box, onKeyDown} = useMenu()
  return <div className="task-picker" ref={box} onKeyDown={onKeyDown}>
    <button className="tpick" aria-haspopup="menu" aria-expanded={show} title={say('보기 고르기')} aria-label={say('보기 고르기: {name}', {name: current.name})} onClick={() => setShow(!show)}>{current.label}</button>
    {show && <div className="menu on card view-menu" role="menu" aria-label={say('패널 보기')}>{groups.map((group, i) => <Fragment key={i}>
      {i > 0 && <hr/>}
      {group.map(c => <button key={c.key} role="menuitem" aria-current={c.key === current.key || undefined}
        onClick={() => { setShow(false); if (c.key !== current.key) choose(c.key) }}>{c.label}</button>)}</Fragment>)}</div>}
  </div>
}
