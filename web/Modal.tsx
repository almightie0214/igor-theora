import type { ReactNode } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { IconButton } from './icons'

/** A choice that would push the page if it opened in place floats over it instead. */
export function Modal({title, close, children}: {title: string; close: () => void; children: ReactNode}) {
  return <Dialog isOpen width={520} aria-label={title} onOpenChange={open => {if (!open) close()}}>
    <div className="modal-head"><h3>{title}</h3><IconButton name="close" label="닫기" onClick={close}/></div>
    {children}
  </Dialog>
}
