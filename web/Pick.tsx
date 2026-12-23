import type { ReactNode } from 'react'
import { Popover } from '@astryxdesign/core/Popover'

/** A quiet button that says what is in use and opens the choices over it. */
export function Pick({label, value, title, open, setOpen, disabled, className = '', children}: {
  label: string; value: string; title?: string; open: boolean; setOpen: (open: boolean) => void; disabled?: boolean; className?: string; children: ReactNode
}) {
  return <Popover label={label} placement="above" padding={0} hasCloseButton={false} isEnabled={!disabled} isOpen={open} onOpenChange={setOpen} className={'pick-pop ' + className} content={open && children}>
    {trigger => <button type="button" className={'pickb ' + className} disabled={disabled} title={title} aria-label={label + ': ' + value} {...trigger}>{value}</button>}
  </Popover>
}
