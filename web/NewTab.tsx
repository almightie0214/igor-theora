import type { KeyboardEvent, ReactNode } from 'react'
import { act, actions, tip, type ActionId } from './actions'
import type { Changed } from './conversation'
import { Icon } from './icons'
import { Lines } from './Summary'
import { say } from './text'

/** What the panel can open, while nothing stands in front of it. The arrow keys go from one to the next. */
export function NewTab({changed, todo, frames}: {changed?: Changed; todo: number; frames: number}) {
  function step(e: KeyboardEvent<HTMLElement>) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('.nrow')], at = rows.indexOf(document.activeElement as HTMLElement), by = e.key === 'ArrowDown' ? 1 : -1
    rows[at < 0 && by < 0 ? rows.length - 1 : (at + by + rows.length) % rows.length].focus()
  }
  const row = (id: ActionId, about?: ReactNode, name = actions[id].name) => <button type="button" className="nrow" title={actions[id].key ? tip(name, id) : undefined} onClick={() => act(id)}>
    <Icon name={actions[id].icon!}/><span className="ell">{name}</span>{about && <span className="sub">{about}</span>}</button>
  return <div className="newpage" tabIndex={-1} onKeyDown={step}><div className="newin">
    <h4>{say('열기')}</h4>
    {row('findFile', undefined, say('파일'))}
    {row('changes', !!changed?.files && <><Lines changed={changed}/>{' · '}{say('파일 {n}개', {n: changed.files})}</>)}
    {row('newTerminal', undefined, say('터미널'))}
    {row('todos', todo || undefined)}
    {row('canvas', frames > 0 && say('화면 {n}개', {n: frames}))}
    {row('agents')}
  </div></div>
}
