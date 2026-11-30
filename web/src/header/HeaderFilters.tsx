import { useEffect, useRef } from 'react';
import type { RefObject } from 'react';
import { Dialog, DialogTrigger } from 'react-aria-components';
import { t } from '../app/language';
import { IconButton } from '../parts/controls';
import { SurfacePopover } from '../parts/surfaces';
import { isEditableKeyTarget } from '../shell/ShellCommandPalette';
import { SlotHost } from './slots';

export function HeaderSearch({ slot, inputRef, folded, isOpen, onOpenChange }: {
  slot: HTMLElement; inputRef: RefObject<HTMLInputElement | null>; folded: boolean;
  isOpen: boolean; onOpenChange: (open: boolean) => void;
}) {
  const pending = useRef(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const openWithFocus = (open: boolean) => { if (open) pending.current = true; onOpenChange(open); };
  useEffect(() => {
    if (folded && isOpen && pending.current) {
      pending.current = false;
      if (!slot.contains(document.activeElement)) inputRef.current?.focus({ preventScroll: true });
    }
  }, [folded, isOpen, slot, inputRef]);
  useEffect(() => {
    const shortcut = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing) return;
      if (event.ctrlKey || event.metaKey || event.altKey || event.key !== '/') return;
      if (isEditableKeyTarget(event.target) || isEditableKeyTarget(document.activeElement)) return;
      event.preventDefault();
      if (folded) {
        if (!document.activeElement || document.activeElement === document.body) {
          triggerRef.current?.focus({ preventScroll: true });
        }
        openWithFocus(true);
      } else {
        inputRef.current?.focus();
      }
    };
    document.addEventListener('keydown', shortcut); return () => document.removeEventListener('keydown', shortcut);
  });
  if (!folded) return <SlotHost node={slot} className="header-search-host" />;
  return <DialogTrigger isOpen={isOpen} onOpenChange={openWithFocus}>
    <IconButton ref={triggerRef} data-layout-focus="header-search" icon="search" label={t('검색')} shortcut="/" />
    <SurfacePopover><Dialog className="surface-popover-dialog" aria-label={t('검색')}>
      <SlotHost node={slot} className="header-search-host" />
    </Dialog></SurfacePopover>
  </DialogTrigger>;
}
