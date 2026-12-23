import { useId, useLayoutEffect, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Icon, type Shape } from './icons'
import { say } from './text'

export interface Found { id: string; name: string; icon?: Shape; detail?: string; side?: ReactNode; run: () => void }

/** A search box over a list. The arrows move the mark, Enter takes the marked row, and the box keeps the focus. */
export function SearchList({label, placeholder, query, setQuery, rows, children}: {
  label: string; placeholder: string; query: string; setQuery: (query: string) => void; rows: Found[]; children?: ReactNode
}) {
  const id = useId()
  const [marked, setMarked] = useState('')
  const at = Math.max(0, rows.findIndex(r => r.id === marked))
  const active = rows[at] && id + '-' + at
  useLayoutEffect(() => { if (active) document.getElementById(active)?.scrollIntoView({block: 'nearest'}) }, [active])
  function key(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || !rows.length) return
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (step) setMarked(rows[(at + step + rows.length) % rows.length].id)
    else if (e.key === 'Enter') rows[at].run()
    else return
    e.preventDefault()
  }
  return <>
    <div className="search-line"><Icon name="search"/><input data-autofocus role="combobox" aria-label={label} placeholder={placeholder} spellCheck={false}
      aria-expanded aria-controls={id} aria-activedescendant={active} aria-autocomplete="list" value={query} onKeyDown={key}
      onChange={e => {setMarked(''); setQuery(e.target.value)}}/></div>
    {children}
    <div className="pick-list" role="listbox" id={id} aria-label={label} onMouseDown={e => e.preventDefault()}>
      {rows.map((r, i) => <div role="option" className="pick-row" key={r.id} id={id + '-' + i} aria-selected={i === at} onClick={r.run}>
        {r.icon && <Icon name={r.icon}/>}<span className="ell">{r.name}</span>{r.detail && <small>{r.detail}</small>}{r.side && <span className="sub">{r.side}</span>}</div>)}
    </div>
    {!rows.length && <p className="pick-none" role="status">{say('찾은 것이 없습니다')}</p>}
  </>
}
