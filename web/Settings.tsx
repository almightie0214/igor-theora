import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { act } from './actions'
import { Icon, IconButton } from './icons'
import { arrived } from './page'
import { sections, type Section } from './route'
import { findSettings, placeOf, settingPath, settingRows, type SettingId } from './settingRows'
import { say } from './text'
import { useViewWidth } from './useColumns'

/** Goes to a line of the section and lights it for a moment. A section may draw it only after it heard from the server. */
function light(pane: HTMLElement, id: string) {
  const watch = new MutationObserver(look)
  function look() {
    const line = Array.from(pane.querySelectorAll<HTMLElement>('[data-setting]')).find(e => e.dataset.setting === id)
    if (!line) return
    watch.disconnect()
    line.scrollIntoView({block: 'center', behavior: matchMedia('(prefers-reduced-motion:reduce)').matches ? 'auto' : 'smooth'})
    line.animate?.([{background: 'var(--sel)', offset: 0}, {background: 'var(--sel)', offset: .75}, {}], 1200)
    line.querySelector<HTMLElement>('button,input,select')?.focus({preventScroll: true})
    arrived()
  }
  watch.observe(pane, {childList: true, subtree: true})
  look()
  return () => watch.disconnect()
}

/** Settings float over the screen they were opened from, at one size whatever the section; only the section scrolls. */
export function SettingsModal({section, line, go, close, children}: {
  section: Section; /** The line to show, by its key. */ line: string; go: (address: string) => void; close: () => void; children: ReactNode
}) {
  const [typed, setTyped] = useState(''), [marked, setMarked] = useState(0)
  // On a phone the sections and the search box take turns in one line.
  const [asked, setAsked] = useState(false), phone = useViewWidth() < 760, finding = phone && asked
  const pane = useRef<HTMLDivElement>(null), here = useRef<HTMLButtonElement>(null)
  useEffect(() => line ? light(pane.current!, line) : undefined, [section, line])
  // The sections pass sideways on a phone: the one that is open comes into view.
  useEffect(() => { if (phone) here.current?.scrollIntoView({block: 'nearest', inline: 'center'}) }, [section, phone, finding])
  const {rows, elsewhere} = findSettings(typed)
  const leave = () => { setTyped(''); setAsked(false) }
  function choose(id: SettingId) {
    leave()
    if (settingRows[id].section !== 'keys') return go(settingPath(id))
    close()
    requestAnimationFrame(() => act('keys'))
  }
  function onKeyDown(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing) return
    if (e.key === 'Escape' && (typed || finding)) { leave(); e.stopPropagation() }
    else if (!rows.length) return
    else if (e.key === 'Enter') choose(rows[marked] ?? rows[0])
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') setMarked((marked + (e.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length)
    else return
    e.preventDefault()
  }
  const hits = !!typed.trim() && <div className="set-hits" onMouseDown={e => e.preventDefault()}>
    <div role="listbox" id="set-hits" aria-label={say('찾은 설정')}>{rows.map((id, i) => <button type="button" key={id} id={'hit-' + id} role="option" tabIndex={-1} aria-selected={i === marked} onClick={() => choose(id)}>
      {settingRows[id].name}<small>{placeOf(id)}</small></button>)}</div>
    {elsewhere.map(({name, where}) => <p key={name}>{name}<small>{where}</small></p>)}
    {!rows.length && !elsewhere.length && <p role="status"><small>{say('맞는 설정이 없습니다')}</small></p>}</div>
  return <Dialog isOpen className="set-dlg" padding={0} width="min(920px, calc(100vw - 48px))" aria-labelledby="settings-title" onOpenChange={open => {if (!open) close()}}>
    <div className="set-side"><h1 id="settings-title" className="visually-hidden">{say('설정')}</h1>
      {phone && !finding ? <IconButton name="search" label={say('설정 찾기')} onClick={() => setAsked(true)}/> :
        <label className="set-find"><Icon name="search"/><input autoFocus={finding} role="combobox" aria-label={say('설정 찾기')} aria-expanded={!!hits} aria-controls="set-hits" aria-activedescendant={hits && rows[marked] ? 'hit-' + rows[marked] : undefined}
          placeholder={say('설정 찾기')} autoComplete="off" spellCheck={false} value={typed} onKeyDown={onKeyDown} onBlur={() => {if (!typed) setAsked(false)}} onChange={e => {setTyped(e.target.value); setMarked(0)}}/></label>}
      {!finding && (hits || <nav className="set-nav" aria-label={say('설정 구역')}>{Object.entries(sections).map(([id, label]) =>
        <button key={id} ref={section === id ? here : undefined} aria-current={section === id ? 'page' : undefined} data-autofocus={section === id || undefined} onClick={() => go('/settings/' + id)}>{label}</button>)}</nav>)}
    </div>
    {/* Beside what scrolls, not in it, so that it stays. */}
    <IconButton className="set-close" name="close" label={say('설정 닫기')} onClick={close}/>
    <div className="set-main" key={section}>
      {finding && hits}
      <div className="set-pane" ref={pane} hidden={finding}>{children}</div>
    </div>
  </Dialog>
}
