import { useContext, type MouseEvent, type ReactNode } from 'react'
import { panelPath } from './api'
import { inApp } from './Desktop'
import { useLongPress } from './menu'
import { asksOut, Leads, linesFor, nameOf, open, staysHere, type Target } from './open'
import { openMenu } from './PointMenu'
import { useOwnPull } from './pulls'
import { hideSecrets } from './Secret'
import { say } from './text'

/** A link in the words or the rows of the screen: a press goes where it leads, one with Ctrl or the middle button the other way,
 * and the right button or a finger that rests on it offers both. children are the words, in place of what it points at. */
export function Link({to, className, role, children}: {to: Target; className?: string; role?: string; children?: ReactNode}) {
  const leads = useContext(Leads), name = hideSecrets(nameOf(to))
  const ownPull = useOwnPull(leads.files?.repo, to.kind === 'web' ? to.address : ''), toPull = () => leads.go(panelPath(leads.files!.conversation, 'pr'), false)
  const here = staysHere(to, leads.files)
  const press = useLongPress<HTMLElement>((_, x, y) => openMenu(name, {x, y}, linesFor(to, leads, ownPull ? {name: say('패널에서 열기'), icon: 'panel', run: toPull} : undefined)))
  if ((to.kind === 'file' || to.kind === 'folder') && !leads.files) return <code>{children ?? name}</code>
  function follow(e: MouseEvent) {
    if (press.suppressClick.current) { press.suppressClick.current = false; return e.preventDefault() }
    if (ownPull && !asksOut(e)) { e.preventDefault(); return toPull() }
    // A browser opens a page of the web itself, in the ways the person knows from it.
    if (e.button > 1 || to.kind === 'web' && !inApp() && (!here || asksOut(e))) return
    e.preventDefault()
    open(to, leads, asksOut(e))
  }
  const events = {onClick: follow, onAuxClick: follow, onContextMenu: press.contextMenu,
    onPointerDown: press.start, onPointerMove: press.move, onPointerUp: press.cancel, onPointerCancel: press.cancel,
    // The browser would start to scroll with the pointer.
    onMouseDown: (e: MouseEvent) => { if (e.button === 1) e.preventDefault() }}
  if (to.kind === 'folder') return <button type="button" className={className ?? 'flink'} title={leads.files!.here ? say('폴더 나무에서 보기 · Ctrl+누르기는 탐색기') : say('폴더 나무에서 보기')} {...events}>{children ?? name}</button>
  if (to.kind === 'file') return <button type="button" className={className ?? 'flink'} title={children ? name : leads.files!.here ? say('패널에서 열기 · Ctrl+누르기는 바깥 프로그램') : say('패널에서 열기')} {...events}>{children ?? name}</button>
  return <a className={className} role={role} href={to.address} title={ownPull ? say('PR 탭에서 열기 · Ctrl+누르기는 GitHub') : here ? say('패널에서 열기 · Ctrl+누르기는 바깥') : children === undefined ? undefined : name} {...to.kind === 'web' && {target: '_blank', rel: 'noopener noreferrer'}} {...events}>{children ?? name}</a>
}
