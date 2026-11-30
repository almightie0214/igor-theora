import { useEffect, useRef } from 'react';
import type { RefObject } from 'react';
import { Dialog, DialogTrigger } from 'react-aria-components';
import { t } from '../app/language';
import { IconButton } from '../parts/controls';
import { SurfacePopover } from '../parts/surfaces';
import { SlotHost } from './slots';

export function HeaderSearch({ slot, inputRef, folded, isOpen, onOpenChange }: {
  slot: HTMLElement; inputRef: RefObject<HTMLInputElement | null>; folded: boolean;
  isOpen: boolean; onOpenChange: (open: boolean) => void;
}) {
  const pending = useRef(false);
  const openWithFocus = (open: boolean) => { if (open) pending.current = true; onOpenChange(open); };
  useEffect(() => {
    if (folded && isOpen && pending.current) {
      pending.current = false;
      if (!slot.contains(document.activeElement)) inputRef.current?.focus({ preventScroll: true });
    }
  }, [folded, isOpen, slot, inputRef]);
  useEffect(() => {
    const shortcut = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        if (folded) openWithFocus(true); else inputRef.current?.focus();
      }
    };
    document.addEventListener('keydown', shortcut); return () => document.removeEventListener('keydown', shortcut);
  });
  if (!folded) return <SlotHost node={slot} className="header-search-host" />;
  return <DialogTrigger isOpen={isOpen} onOpenChange={openWithFocus}>
    <IconButton data-layout-focus="header-search" icon="search" label={t('검색')} shortcut="Ctrl+K" />
    <SurfacePopover><Dialog className="surface-popover-dialog" aria-label={t('검색')}>
      <SlotHost node={slot} className="header-search-host" />
    </Dialog></SurfacePopover>
  </DialogTrigger>;
}
