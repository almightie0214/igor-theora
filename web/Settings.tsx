import type { ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { IconButton } from './icons'
import { sections, type Section } from './route'
import { say } from './text'

/** Settings float over the screen they were opened from, at one size whatever the section; only the section scrolls. */
export function SettingsModal({section, choose, close, children}: {section: Section; choose: (s: Section) => void; close: () => void; children: ReactNode}) {
  return <Dialog isOpen className="set-dlg" padding={0} width="min(920px, calc(100vw - 48px))" aria-labelledby="settings-title" onOpenChange={open => {if (!open) close()}}>
    <div className="set-side"><h1 id="settings-title">{say('설정')}</h1>
      <nav className="set-nav" aria-label={say('설정 구역')}>{Object.entries(sections).map(([id, label]) =>
        <button key={id} aria-current={section === id ? 'page' : undefined} data-autofocus={section === id || undefined} onClick={() => choose(id as Section)}>{label}</button>)}</nav>
    </div>
    <div className="set-main" key={section}><IconButton className="set-close" name="close" label={say('설정 닫기')} onClick={close}/>
      <div className="set-pane">{children}</div>
    </div>
  </Dialog>
}
