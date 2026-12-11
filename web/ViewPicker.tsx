import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react'
import type { Task } from './api'
import { taskDot } from './conversation'
import { Icon } from './icons'

/** What the panel can show for this conversation. key: changes, todos, task:<id> or file:<path>. */
export interface PanelChoice { key: string; label: ReactNode; name: string }

const viewNames = {changes: '변경', todos: '할 일'}
export const viewChoice = (key: keyof typeof viewNames): PanelChoice =>
  ({key, name: viewNames[key], label: <><Icon name={key === 'todos' ? 'todo' : 'changes'}/><span className="tt">{viewNames[key]}</span></>})
export const taskChoice = (t: Task): PanelChoice =>
  ({key: 'task:' + t.id, name: t.id + ' ' + t.title, label: <><i className={'dot ' + taskDot(t)}/><span className="id">{t.id}</span><span className="tt">{t.title}</span></>})
export const fileChoice = (path: string): PanelChoice =>
  ({key: 'file:' + path, name: path, label: <><Icon name="file"/><span className="tt mono">{path}</span></>})

/** The conversation's views that have something to show, its Tasks, then the files opened in this tab. */
export function panelChoices(changed: boolean, todos: boolean, tasks: Task[], files: string[]) {
  return [[...changed ? [viewChoice('changes')] : [], ...todos ? [viewChoice('todos')] : []],
    tasks.map(taskChoice), files.map(fileChoice)].filter(group => group.length)
}

export function ViewPicker({current, groups, choose}: {current: PanelChoice; groups: PanelChoice[][]; choose: (key: string) => void}) {
  const [show, setShow] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!show) return
    box.current?.querySelector<HTMLElement>('[role=menuitem][aria-current=true], [role=menuitem]')?.focus()
    const outside = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setShow(false) }
    const escape = (e: KeyboardEvent) => { if (e.key === 'Escape') setShow(false) }
    document.addEventListener('pointerdown', outside); document.addEventListener('keydown', escape)
    return () => { document.removeEventListener('pointerdown', outside); document.removeEventListener('keydown', escape) }
  }, [show])
  function move(e: React.KeyboardEvent) {
    const step = {ArrowDown: 1, ArrowUp: -1}[e.key]
    if (!step) return
    e.preventDefault()
    const items = [...box.current!.querySelectorAll<HTMLElement>('[role=menuitem]')]
    items[(items.indexOf(document.activeElement as HTMLElement) + step + items.length) % items.length]?.focus()
  }
  return <div className="task-picker" ref={box}>
    <button className="tpick" aria-haspopup="menu" aria-expanded={show} title="보기 고르기" aria-label={'보기 고르기: ' + current.name} onClick={() => setShow(!show)}>{current.label}</button>
    {show && <div className="menu on card view-menu" role="menu" aria-label="패널 보기" onKeyDown={move}>{groups.map((group, i) => <Fragment key={i}>
      {i > 0 && <hr/>}
      {group.map(c => <button key={c.key} role="menuitem" aria-current={c.key === current.key || undefined}
        onClick={() => { setShow(false); if (c.key !== current.key) choose(c.key) }}>{c.label}</button>)}</Fragment>)}</div>}
  </div>
}
