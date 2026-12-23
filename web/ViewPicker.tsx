import { Fragment, type ReactNode } from 'react'
import { actions, tip } from './actions'
import type { Task } from './api'
import { taskDot, type View } from './conversation'
import { Icon } from './icons'
import { useMenu } from './menu'
import { say } from './text'

/** What the panel can show for this conversation. key: agents, changes, canvas, terminal, todos, task:<id>, file:<path> or visual:<id>. */
export interface PanelChoice { key: string; label: ReactNode; name: string; count?: number }

type ViewKey = 'agents' | 'changes' | 'canvas' | 'terminal' | 'todos'
export const viewChoice = (key: ViewKey, count?: number) =>
  ({key, count, name: actions[key].name, label: <><Icon name={actions[key].icon!}/><span className="tt">{actions[key].name}</span></>})
export const taskChoice = (t: Task): PanelChoice =>
  ({key: 'task:' + t.id, name: t.id + ' ' + t.title, label: <><i className={'dot ' + taskDot(t)}/><span className="id">{t.id}</span><span className="tt">{t.title}</span></>})
export const fileChoice = (path: string): PanelChoice =>
  ({key: 'file:' + path, name: path, label: <><Icon name="file"/><span className="tt mono">{path}</span></>})

export const visualChoice = (v: {id: number; title: string}): PanelChoice =>
  ({key: 'visual:' + v.id, name: v.title, label: <><Icon name="expand"/><span className="tt">{v.title}</span></>})

/** The picker, the quick bar and the acts that open a view offer the same conversation views. */
export function conversationViews(conv: string, view?: View) {
  if (!conv) return []
  const views = [viewChoice('agents')]
  if (view?.turns.length) views.push(viewChoice('changes', view.turns.length))
  if (view?.canvas.frames) views.push(viewChoice('canvas', view.canvas.frames))
  views.push(viewChoice('terminal'))
  if (view?.todos.length) views.push(viewChoice('todos', view.todos.filter(t => t.status !== 'done').length))
  return views
}

export function PanelQuick({views, current, choose}: {views: ReturnType<typeof conversationViews>; current: string; choose: (key: string) => void}) {
  return <nav role="navigation" aria-label={say('패널 빠른 전환')} className="panel-quick">
    {views.map(v => <button key={v.key} className="ptab" title={tip(v.name, v.key)} aria-current={v.key === current ? 'page' : undefined}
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
