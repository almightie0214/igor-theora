import { useEffect, useState, type ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { Icon, IconButton } from './icons'
import { say } from './text'

/** A choice that would push the page if it opened in place floats over it instead. */
export function Modal({title, close, children}: {title: string; close: () => void; children: ReactNode}) {
  return <Dialog isOpen width={520} aria-label={title} onOpenChange={open => {if (!open) close()}}>
    <div className="modal-head"><h3>{title}</h3><IconButton name="close" label={say('닫기')} onClick={close}/></div>
    {children}
  </Dialog>
}

/** Something small that cannot be undone takes a second press in the same place, and lets go after three seconds. */
export function SureButton({label, sure, run}: {label: string; sure: string; run: () => void}) {
  const [asked, setAsked] = useState(false)
  useEffect(() => {
    if (!asked) return
    const timer = setTimeout(() => setAsked(false), 3000)
    return () => clearTimeout(timer)
  }, [asked])
  return <button type="button" className={asked ? 'btn sure' : 'btn'} onBlur={() => setAsked(false)}
    onClick={e => {if (!asked) setAsked(true); else if (e.detail < 2) run()}}>{asked ? sure : label}</button>
}

export function ConfirmAction({title,description,action,close,confirm}: {
  title:string; description:string; action:'stop'|'delete'; close:()=>void; confirm:()=>void
}) {
  return <Dialog isOpen className="s-dialog stop-dialog" width={420} role="alertdialog" aria-label={title}
    onOpenChange={open => {if (!open) close()}}
    onKeyDownCapture={event => {
      if (event.key === 'Enter') {event.preventDefault(); event.stopPropagation(); close()}
    }}>
    <header>{title}</header>
    <div className="s-dialog-body">{description}</div>
    <footer><small>{say('Enter = 취소 · Esc = 닫기')}</small>
      <button className="s-text" data-autofocus onClick={close}>{say('취소')}</button>
      <button className="s-text danger" onClick={() => {close(); confirm()}}><Icon name={action === 'stop' ? 'stop' : 'trash'}/>{action === 'stop' ? say('멈춤') : say('지우기')}</button>
    </footer>
  </Dialog>
}
