import type { ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { Icon, IconButton } from './icons'

/** A choice that would push the page if it opened in place floats over it instead. */
export function Modal({title, close, children}: {title: string; close: () => void; children: ReactNode}) {
  return <Dialog isOpen width={520} aria-label={title} onOpenChange={open => {if (!open) close()}}>
    <div className="modal-head"><h3>{title}</h3><IconButton name="close" label="닫기" onClick={close}/></div>
    {children}
  </Dialog>
}

export function ConfirmAction({title,description,action,close,confirm}: {
  title:string; description:string; action:'멈춤'|'지우기'; close:()=>void; confirm:()=>void
}) {
  return <Dialog isOpen className="s-dialog stop-dialog" width={420} role="alertdialog" aria-label={title}
    onOpenChange={open => {if (!open) close()}}
    onKeyDownCapture={event => {
      if (event.key === 'Enter') {event.preventDefault(); event.stopPropagation(); close()}
    }}>
    <header>{title}</header>
    <div className="s-dialog-body">{description}</div>
    <footer><small>Enter = 취소 · Esc = 닫기</small>
      <button className="s-text" data-autofocus onClick={close}>취소</button>
      <button className="s-text danger" onClick={() => {close(); confirm()}}><Icon name={action === '멈춤' ? 'stop' : 'trash'}/>{action}</button>
    </footer>
  </Dialog>
}
