import { useEffect, useRef } from 'react';
import type { RefObject } from 'react';
import { Dialog, DialogTrigger, Label, ListBox, ListBoxItem, Select, SelectValue, Text } from 'react-aria-components';
import { t } from '../app/language';
import type { Address } from '../app/address';
import { useDataSelector } from '../data';
import { Button, Icon, IconButton } from '../parts/controls';
import { SurfacePopover } from '../parts/surfaces';
import { useHeaderProjects } from './HeaderServices';
import type { Project } from './HeaderServices';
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
export function ProjectFilter({ address, onChange, isOpen, onOpenChange }: {
  address: Address; onChange: (project: string) => void; isOpen: boolean; onOpenChange: (open: boolean) => void;
}) {
  const { projects } = useHeaderProjects();
  const projectName = useDataSelector(state => state.sources[address.project]?.project?.name);
  const missing = address.project && !projects.some(project => project.id === address.project)
    ? [{ id: address.project, name: String(projectName ?? address.project) }] : [];
  const items: Project[] = [...(address.list === 'decisions' ? [] : [{ id: '', name: t('전체 프로젝트') }]), ...missing, ...projects];
  return <div className="header-project" data-layout-focus="header-project"><Select className="surface-select" selectedKey={address.project}
    isOpen={isOpen} onOpenChange={onOpenChange} onSelectionChange={key => onChange(String(key ?? ''))}>
    <Label>{t('프로젝트')}</Label><Button><SelectValue /><Icon name="down" /></Button>
    <SurfacePopover><ListBox className="surface-menu" items={items}>
      {item => <ListBoxItem id={item.id} textValue={item.name} className="surface-item">
        {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label" className="surface-label">{item.name}</Text>
          {item.error && <Text slot="description" className="surface-description">{item.error}</Text>}</>}
      </ListBoxItem>}
    </ListBox></SurfacePopover>
  </Select></div>;
}
