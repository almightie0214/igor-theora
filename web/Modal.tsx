import { useEffect, useState, type ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { Icon, IconButton } from './icons'
import { say } from './text'

/** A choice that would push the page if it opened in place floats over it instead. The head stays while the rest scrolls. */
export function Modal({title, width = '32.5rem', close, children}: {title: string; width?: string; close: () => void; children: ReactNode}) {
  return <Dialog isOpen width={width} aria-label={title} onOpenChange={open => {if (!open) close()}}>
    <div className="modal-head"><h3>{title}</h3><IconButton name="close" label={say('닫기')} onClick={close}/></div>
    <div className="modal-body">{children}</div>
  </Dialog>
}

/** Something small that cannot be undone takes a second press in the same place, and lets go after three seconds.
 * Without sure words one press does it. An icon's button says its name. */
export function SureButton({label, name, sure, className = 'btn', run}: {label: ReactNode; name?: string; sure: string; className?: string; run: () => void}) {
  const [asked, setAsked] = useState(false)
  useEffect(() => {
    if (!asked) return
    const timer = setTimeout(() => setAsked(false), 3000)
    return () => clearTimeout(timer)
  }, [asked])
  return <button type="button" className={asked ? className + ' sure' : className} title={asked ? undefined : name} aria-label={asked ? undefined : name}
    onBlur={() => setAsked(false)} onClick={e => {if (sure && !asked) return setAsked(true); if (!sure || e.detail < 2) { setAsked(false); run() }}}>{asked ? sure : label}</button>
}

export function ConfirmAction({title,description,action,label = action === 'stop' ? say('멈춤') : say('지우기'),close,cancel,confirm}: {
  title:string; description:ReactNode; action:'stop'|'delete'|'pr'; label?:string; /** Takes the question off the screen, whatever the answer. */ close?:()=>void
  /** Tells somebody else who asked that the person does not want it. */ cancel?:()=>void; confirm:()=>void
}) {
  const leave = () => {close?.(); cancel?.()}
  return <Dialog isOpen className="s-dialog stop-dialog" width="26.25rem" role="alertdialog" aria-label={title}
    onOpenChange={open => {if (!open) leave()}}
    onKeyDownCapture={event => {
      if (event.key === 'Enter') {event.preventDefault(); event.stopPropagation(); leave()}
    }}>
    <header>{title}</header>
    <div className="s-dialog-body">{description}</div>
    <footer><small>{say('Enter = 취소 · Esc = 닫기')}</small>
      <button className="s-text" data-autofocus onClick={leave}>{say('취소')}</button>
      <button className="s-text danger" onClick={() => {close?.(); confirm()}}><Icon name={action === 'delete' ? 'trash' : action}/>{label}</button>
    </footer>
  </Dialog>
}
