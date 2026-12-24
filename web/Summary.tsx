import type { ReactNode } from 'react'
import { isRunning } from './api'
import { Busy, Standing, type Item } from './attention'
import type { Changed } from './conversation'
import { ago } from './detail'
import { Icon, type Shape } from './icons'
import { say } from './text'
import './summary.css'

export const Lines = ({changed: {added, deleted}}: {changed: Changed}) => <span><span className="plus">+{added}</span> <span className="minus">−{deleted}</span></span>

const Fact = ({icon, children}: {icon: Shape; children: ReactNode}) => <div className="fact"><Icon name={icon}/>{children}</div>

/** What is known of a conversation without asking the server or Git: all of it came with the list. */
export function Summary({item: {title, repo, at, chat, kids}}: {item: Item}) {
  const {answer, branch, changed, playground, active_at} = chat!
  return <div className="summary">
    <b className="priv">{title}</b>
    <Standing at={at}/>
    {at.state !== 'seen' && at.kind !== 'answer' && at.line && <div className={'why priv' + (at.kind === 'permission' || at.kind === 'work' ? ' mono' : '')}>{at.line}</div>}
    {answer && <div className="said priv">{answer}</div>}
    <hr/>
    <Fact icon="folder"><span className="priv">{playground ? say('플레이그라운드') : repo}</span></Fact>
    {branch && <Fact icon="branch"><span className="priv">{branch}</span></Fact>}
    {!!changed?.files && <Fact icon="changes"><Lines changed={changed}/><span className="names priv">{changed.names.join(', ')}{changed.files > 2 && ' ' + say('외 {n}', {n: changed.files - 2})}</span></Fact>}
    {kids.map(t => <div className="fact" key={t.id}>{isRunning(t) ? <Busy label={say('작업 중')}/> : <i className="dot rest"/>}<span className="task-id">{t.id}</span><span className="names priv">{t.title}</span></div>)}
    <Fact icon="record"><span>{ago(active_at)}</span></Fact>
  </div>
}
