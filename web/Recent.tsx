import { useEffect, useState } from 'react'
import { act, useActions, useHeldKeys } from './actions'
import { readRecent } from './page'
import { Named, type About } from './TabBar'
import { say } from './text'
import { toast } from './Toast'

/** What was used last, to go back to with one press, or to choose from while the key is held. */
export function Recent({here, exists, about, project, go}: {
  /** The side in use, unless the overview lies over it. */
  here: string; exists: (side: string) => boolean; about: (side: string) => About; project: (side: string) => string; go: (side: string) => void
}) {
  const [open, setOpen] = useState<{list: string[]; at: number}>()
  // A quick press goes back without a list on the way.
  const [drawn, setDrawn] = useState(false)
  function leave(to?: string) {
    setOpen(undefined)
    if (!to) return
    go(to)
    requestAnimationFrame(() => act('box'))
  }
  function start(e?: KeyboardEvent) {
    const list = readRecent().filter(side => side !== '/' && side !== '/archive' && exists(side)).slice(0, 9), at = list[0] === here ? 1 : 0
    if (!list[at]) return toast(say('아직 오간 대화가 없습니다'))
    if (e) setOpen({list, at})
    else leave(list[at])
  }
  useActions({lastChat: start})
  useHeldKeys(open && (e => {
    const step = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : !['Tab', 'Backquote'].includes(e.code) ? 0 : e.shiftKey ? -1 : 1
    if (e.key === 'Escape') leave()
    else if (step) setOpen({...open, at: (open.at + step + open.list.length) % open.list.length})
  }))
  useEffect(() => {
    if (!open) return
    const timer = setTimeout(() => setDrawn(true), 140)
    return () => { clearTimeout(timer); setDrawn(false) }
  }, [!open])
  useEffect(() => {
    if (!open) return
    function up(e: KeyboardEvent) {
      if (!['Alt', 'Control', 'Meta'].includes(e.key)) return
      // Alt alone would go on to the browser's menu.
      e.preventDefault()
      leave(open!.list[open!.at])
    }
    const stop = () => leave()
    window.addEventListener('keyup', up, true)
    window.addEventListener('blur', stop)
    return () => {
      window.removeEventListener('keyup', up, true)
      window.removeEventListener('blur', stop)
    }
  }, [open])
  return open && drawn && <div className="recent" role="listbox" aria-label={say('최근에 본 대화')} onMouseDown={e => e.preventDefault()}>
    {open.list.map((side, i) => <div key={side} role="option" className="pick-row" aria-selected={i === open.at} onClick={() => leave(side)}>
      <Named of={about(side)}/><span className="sub priv">{project(side)}</span></div>)}
  </div>
}
