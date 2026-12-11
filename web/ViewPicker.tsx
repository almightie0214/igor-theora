import { Fragment, type ReactNode } from 'react'
import type { Task } from './api'
import { taskDot } from './conversation'
import { Icon } from './icons'
import { useMenu } from './menu'

/** What the panel can show for this conversation. key: agents, changes, canvas, terminal, todos, task:<id>, file:<path> or visual:<id>. */
export interface PanelChoice { key: string; label: ReactNode; name: string }

const viewNames = {agents: '관계도', changes: '변경', canvas: '캔버스', terminal: '터미널', todos: '할 일'}
const viewIcons = {agents: 'graph', changes: 'changes', canvas: 'canvas', terminal: 'term', todos: 'todo'} as const
export const viewChoice = (key: keyof typeof viewNames): PanelChoice =>
  ({key, name: viewNames[key], label: <><Icon name={viewIcons[key]}/><span className="tt">{viewNames[key]}</span></>})
export const taskChoice = (t: Task): PanelChoice =>
  ({key: 'task:' + t.id, name: t.id + ' ' + t.title, label: <><i className={'dot ' + taskDot(t)}/><span className="id">{t.id}</span><span className="tt">{t.title}</span></>})
export const fileChoice = (path: string): PanelChoice =>
  ({key: 'file:' + path, name: path, label: <><Icon name="file"/><span className="tt mono">{path}</span></>})

export const visualChoice = (v: {id: number; title: string}): PanelChoice =>
  ({key: 'visual:' + v.id, name: v.title, label: <><Icon name="expand"/><span className="tt">{v.title}</span></>})

/** The conversation's views that have something to show, its Tasks, then the files and drawings opened in this tab. The agent graph and the terminal are always there for a conversation. */
export function panelChoices(conversation: boolean, changed: boolean, canvas: boolean, todos: boolean, tasks: Task[], files: string[], visuals: {id: number; title: string}[]) {
  return [[...conversation ? [viewChoice('agents')] : [], ...changed ? [viewChoice('changes')] : [], ...canvas ? [viewChoice('canvas')] : [],
    ...conversation ? [viewChoice('terminal')] : [], ...todos ? [viewChoice('todos')] : []],
    tasks.map(taskChoice), [...files.map(fileChoice), ...visuals.map(visualChoice)]].filter(group => group.length)
}

export function ViewPicker({current, groups, choose}: {current: PanelChoice; groups: PanelChoice[][]; choose: (key: string) => void}) {
  const {show, setShow, box, onKeyDown} = useMenu()
  return <div className="task-picker" ref={box} onKeyDown={onKeyDown}>
    <button className="tpick" aria-haspopup="menu" aria-expanded={show} title="보기 고르기" aria-label={'보기 고르기: ' + current.name} onClick={() => setShow(!show)}>{current.label}</button>
    {show && <div className="menu on card view-menu" role="menu" aria-label="패널 보기">{groups.map((group, i) => <Fragment key={i}>
      {i > 0 && <hr/>}
      {group.map(c => <button key={c.key} role="menuitem" aria-current={c.key === current.key || undefined}
        onClick={() => { setShow(false); if (c.key !== current.key) choose(c.key) }}>{c.label}</button>)}</Fragment>)}</div>}
  </div>
}
