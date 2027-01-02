import { Fragment, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { act } from './actions'
import { Icon, IconButton } from './icons'
import { arrived } from './page'
import { sections, type Section } from './route'
import { findSettings, placeOf, settingPath, settingRows, type SettingId } from './settingRows'
import { say } from './text'
import { askUpdate } from './updates'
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

/** The sections after which a line parts the list: what the person sees and hears, what models do, this PC. */
const parted: Section[] = ['alerts', 'tools']
const ids = Object.keys(sections) as Section[]

/** Settings float over the screen they were opened from, at one size whatever the section; only the section scrolls.
 * On a phone the list of sections is a screen, and a section another. */
export function SettingsModal({section, inner, line, mend, go, close, children}: {
  section: Section | 'list'; /** The page that is open in the section. */ inner: string; /** The line to show, by its key. */ line: string
  /** The sections with something to put right. */ mend: Section[]; go: (address: string) => void; close: () => void; children: ReactNode
}) {
  const [typed, setTyped] = useState(''), [marked, setMarked] = useState(0), phone = useViewWidth() < 760
  const pane = useRef<HTMLDivElement>(null), side = useRef<HTMLDivElement>(null), head = useRef<HTMLDivElement>(null), was = useRef({section, inner})
  useEffect(() => askUpdate('check'), [])
  useEffect(() => line && pane.current ? light(pane.current, line) : undefined, [section, inner, line])
  // What was pressed may be gone from the screen: coming back gives its line the focus, and a new screen of a phone its way back.
  useEffect(() => {
    const last = was.current
    was.current = {section, inner}
    if (inner && inner !== last.inner && !line) pane.current!.parentElement!.scrollTop = 0
    if (last.section === section && last.inner && !inner) pane.current?.querySelector<HTMLElement>('[data-page="' + CSS.escape(last.inner) + '"]')?.focus()
    else if (phone && last.section !== section) (section === 'list' ? side.current?.querySelector<HTMLElement>('[data-section="' + last.section + '"]') : head.current?.querySelector('button'))?.focus()
  }, [section, inner])
  const {rows, elsewhere} = findSettings(typed)
  function choose(id: SettingId) {
    setTyped('')
    if (settingRows[id].section !== 'keys') return go(settingPath(id))
    close()
    requestAnimationFrame(() => act('keys'))
  }
  function onKeyDown(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing) return
    if (e.key === 'Escape' && typed) { setTyped(''); e.stopPropagation() }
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
    {(!phone || section === 'list') && <div className="set-side" ref={side}><h1 id="settings-title" className={phone ? undefined : 'visually-hidden'}>{say('설정')}</h1>
      <label className="set-find"><Icon name="search"/><input role="combobox" aria-label={say('설정 찾기')} aria-expanded={!!hits} aria-controls="set-hits" aria-activedescendant={hits && rows[marked] ? 'hit-' + rows[marked] : undefined}
        placeholder={say('설정 찾기')} autoComplete="off" spellCheck={false} value={typed} onKeyDown={onKeyDown} onChange={e => {setTyped(e.target.value); setMarked(0)}}/></label>
      {hits || <nav className="set-nav" aria-label={say('설정 구역')}>{ids.map((id, i) => <Fragment key={id}>
        <button data-section={id} aria-current={section === id ? 'page' : undefined} data-autofocus={section === id || section === 'list' && !i || undefined} onClick={() => go('/settings/' + id)}>
          <span>{sections[id]}</span>{mend.includes(id) && <i className="dot err" role="img" aria-label={say('고칠 것이 있습니다')}/>}{phone && <Icon name="chev"/>}</button>
        {parted.includes(id) && <hr/>}</Fragment>)}</nav>}
    </div>}
    {/* Beside what scrolls, not in it, so that it stays. */}
    <IconButton className="set-close" name="close" label={say('설정 닫기')} onClick={close}/>
    {section !== 'list' && <div className="set-main" key={section}>
      {/* Where the list is not in sight, the section says its name. A page inside says its own. */}
      {phone && <div className="set-title" ref={head}><IconButton name="back" label={say('뒤로')} data-autofocus onClick={() => go('/settings')}/><h1 id="settings-title">{sections[section]}</h1></div>}
      <div className="set-pane" ref={pane}>{children}</div>
    </div>}
  </Dialog>
}
