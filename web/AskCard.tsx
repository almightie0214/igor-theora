import type { ReactNode } from 'react'
import type { CardPanelProps } from './Chat'
import type { Pending } from './conversation'
import { IconButton } from './icons'
import { say } from './text'

export interface AskProps extends CardPanelProps {
  p: Pending; conversation: string; refresh: () => void
  folded: boolean; fold: () => void
  /** Typing goes on in the message box. */
  back: () => void
}

/** What waits for the person's answer. It stands on the message box, so it shows wherever the conversation is scrolled,
 * and folds to one line. Its answer so far stays while it is folded. */
export function AskCard({p, className, title, note, line, folded, fold, children}: Pick<AskProps, 'p' | 'folded' | 'fold'> & {
  className: string; title: string; note?: string; line?: string; children: ReactNode
}) {
  const id = 'ask-' + p.id
  return <section className={'card ask-card ' + className + (folded ? ' folded' : '')} aria-labelledby={id}>
    <h3 id={id}><i className="dot warn"/>{folded
      ? <button type="button" className="go" onClick={fold}><b>{title}</b><span>{line}</span></button>
      : <><span className="ask-title">{title}</span>{note && <span className="dim">{note}</span>}</>}
      <IconButton name={folded ? 'up' : 'down'} label={folded ? say('펴기') : say('접기')} onClick={fold}/></h3>
    <div className="ask-body" hidden={folded}>{children}</div>
  </section>
}
/** The number that picks a row. A device without a keyboard does not show it. */
export const Num = ({n}: {n: number}) => <kbd className="num" aria-hidden="true">{n}</kbd>
