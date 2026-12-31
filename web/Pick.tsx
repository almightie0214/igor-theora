import type { ReactNode } from 'react'
import { Icon, type Shape } from './icons'
import { Popover } from '@astryxdesign/core/Popover'

/** A quiet button that says what is in use and opens the choices over it. icon: what stands for it where there is no room for the words. */
export function Pick({label, value, title, open, setOpen, disabled, className = '', icon, children}: {
  label: string; value: string; title?: string; open: boolean; setOpen: (open: boolean) => void; disabled?: boolean; className?: string; icon?: Shape; children: ReactNode
}) {
  return <Popover label={label} placement="above" padding={0} hasCloseButton={false} isEnabled={!disabled} isOpen={open} onOpenChange={setOpen} className={'pick-pop ' + className} content={open && children}>
    {trigger => <button type="button" className={'pickb ' + className} disabled={disabled} title={title} aria-label={label + ': ' + value} {...trigger}>{icon ? <><Icon name={icon}/><span>{value}</span></> : value}</button>}
  </Popover>
}
