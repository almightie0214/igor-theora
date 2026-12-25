import { Fragment, useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Icon, IconButton, type Shape } from './icons'
import { oneLine, firstWords } from './Secret'
import { say } from './text'
import { toast } from './Toast'

export interface Found {
  id: string; name: string; icon?: Shape; detail?: ReactNode; side?: ReactNode; run: () => void
  /** The detail stands under the name. */
  tall?: boolean
  /** The one in use now. */
  on?: boolean
  /** Why it cannot be picked now. */
  off?: string
  /** What can be done with it besides. */
  also?: {icon: Shape; name: string; run: () => void}
  /** Its name and detail are painted over while others look at the screen. */
  priv?: boolean
  /** What picking it means, for the pointer that rests on it. */
  title?: string
  /** The address it opens, for the middle button, which opens it in a tab of its own. */
  place?: string
  /** Shown over the first of a group. */
  head?: ReactNode
}

const priv = (r: Found) => r.priv ? ' priv' : ''
const take = (r: Found) => { if (r.off) toast(r.off); else r.run() }

/** The arrows move the mark and Enter takes the marked row, while the focus stays where it is. */
function useRows(rows: Found[], fresh: boolean, onMark?: (id?: string) => void) {
  const id = useId()
  const [marked, setMarked] = useState('')
  const start = fresh ? rows.findIndex(r => r.on) : 0
  const at = Math.max(0, rows.findIndex(r => r.id === marked), marked ? 0 : start)
  const active = rows[at] && id + '-' + at
  // A row the pointer is on is in sight already.
  const pointed = useRef('')
  useLayoutEffect(() => { if (active && rows[at].id !== pointed.current) document.getElementById(active)?.scrollIntoView({block: 'nearest'}) }, [active])
  const current = rows[at]?.id
  useEffect(() => onMark?.(current), [current])
  function onKeyDown(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || !rows.length) return
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    pointed.current = ''
    if (step) setMarked(rows[(at + step + rows.length) % rows.length].id)
    else if (e.key === 'Enter') take(rows[at])
    else return
    e.preventDefault()
  }
  const options = rows.map((r, i) => <Fragment key={r.id}>{r.head}
    <div role="option" className={r.on ? 'pick-row on' : 'pick-row'} id={id + '-' + i} aria-selected={i === at} aria-current={r.on || undefined} aria-disabled={!!r.off || undefined} title={r.off ?? (r.title && firstWords(r.title))} data-place={r.place} onClick={() => take(r)} onMouseMove={() => {if (i !== at) {pointed.current = r.id; setMarked(r.id)}}}>
      {r.icon && <Icon name={r.icon}/>}{r.tall ? <span className="names"><span className={'ell' + priv(r)}>{oneLine(r.name)}</span><small className={priv(r)}>{r.detail}</small></span> :
        <><span className={'ell' + priv(r)}>{oneLine(r.name)}</span>{r.detail && <small className={priv(r)}>{r.detail}</small>}</>}{r.side && <span className="sub">{r.side}</span>}
      {r.also && <IconButton name={r.also.icon} label={r.also.name} onClick={e => { e.stopPropagation(); r.also!.run() }}/>}</div></Fragment>)
  return {id, active, onKeyDown, options, restart: () => setMarked('')}
}

/** A search box over a list. */
export function SearchList({label, placeholder, query, setQuery, rows, none = say('찾은 것이 없습니다'), onMark, children}: {
  /** Told of the marked row. */
  onMark?: (id?: string) => void
  label: string; placeholder: string; query: string; setQuery: (query: string) => void; rows: Found[]; none?: string; children?: ReactNode
}) {
  const {id, active, onKeyDown, options, restart} = useRows(rows, !query, onMark)
  return <>
    <div className="search-line"><Icon name="search"/><input data-autofocus role="combobox" aria-label={label} placeholder={placeholder} spellCheck={false}
      aria-expanded aria-controls={id} aria-activedescendant={active} aria-autocomplete="list" value={query} onKeyDown={onKeyDown}
      onChange={e => {restart(); setQuery(e.target.value)}}/></div>
    {children}
    <div className="pick-list" role="listbox" id={id} aria-label={label} onMouseDown={e => e.preventDefault()}>{options}</div>
    {!rows.length && <p className="pick-none" role="status">{none}</p>}
  </>
}

/** The same list for a few choices, without the search box. */
export function ChoiceList({label, rows}: {label: string; rows: Found[]}) {
  const {id, active, onKeyDown, options} = useRows(rows, true)
  return <div className="pick-list" role="listbox" id={id} aria-label={label} tabIndex={0} data-autofocus aria-activedescendant={active} onKeyDown={onKeyDown}>{options}</div>
}
