import { useState } from 'react';
import { Menu, MenuItem, MenuSection, MenuTrigger, Text } from 'react-aria-components';
import { t } from '../../app/language';
import type { BoardView } from '../../app/address';
import { useNavigate } from '../../app/navigation';
import { HeaderTools } from '../../header/HeaderTools';
import { Icon, IconButton, IconToggle, Segments } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import { LayoutFocus, layoutTarget } from '../../shell/LayoutFocus';
import { focusVisible } from '../../shell/ScreenRegion';
import { useMedia, writePreference } from '../../shell/environment';
import { boardHref } from './addresses';
import type { BoardContext, BoardSlots } from './BoardScreen';

export function BoardTools({ context, slots, grouped, setGrouped }: {
  context: BoardContext; slots: BoardSlots; grouped: boolean; setGrouped: (value: boolean) => void;
}) {
  const navigate = useNavigate(), { address } = context;
  const phone = useMedia('(width < 760px)'), [open, setOpen] = useState(false);
  const view = address.boardView ?? 'status', canGroup = !address.project && view !== 'graph';
  const views = [{ id: 'status', label: t('상태별'), icon: 'list' }, { id: 'goals', label: t('Goal별'), icon: 'layers' },
    { id: 'graph', label: t('그래프'), icon: 'graph' }] as const;
  const changeView = (next: string) => {
    writePreference('boardView', next); navigate(boardHref(address, next as BoardView));
  };
  const changeGroup = (value: boolean) => { setGrouped(value); writePreference('boardProjectGroups', value ? 'on' : 'off'); };
  // Keep an open menu's trigger across width changes; hand off only after closing.
  return <HeaderTools><LayoutFocus mode={`${phone}:${open}`} resolve={(_saved, root) =>
    layoutTarget(root, 'board-tools')?.querySelector<HTMLElement>('input:checked') ?? layoutTarget(root, 'board-tools')}>
    <div hidden={phone || open} className="board-wide-tools" data-layout-focus="board-tools">
      <Segments label={t('보드 보기')} value={view} onChange={changeView} items={views} />
      {canGroup && <IconToggle icon="folder" label={t('프로젝트로 묶기')} isSelected={grouped} onChange={changeGroup} />}
      {slots.tools?.(context)}
    </div>
    <MenuTrigger isOpen={open} onOpenChange={setOpen}>
      <IconButton icon={views.find(item => item.id === view)!.icon} hidden={!phone && !open}
        onFocus={event => {
          if (!phone && !open) focusVisible(event.currentTarget.parentElement?.querySelector<HTMLInputElement>('input:checked'));
        }}
        label={t('보드 보기') + ' · ' + views.find(item => item.id === view)!.label} data-layout-focus="board-tools" />
      <SurfacePopover><Menu aria-label={t('보드 보기')} aria-labelledby="" className="surface-menu"
        onAction={key => { if (key === 'group') changeGroup(!grouped); else changeView(String(key)); }}>
        <MenuSection selectionMode="single" selectedKeys={[view]}>
          {views.map(item => <MenuItem key={item.id} id={item.id} textValue={item.label} className="surface-item">
            {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label">{item.label}</Text></>}
          </MenuItem>)}
        </MenuSection>
        {canGroup && <MenuSection selectionMode="multiple" selectedKeys={grouped ? ['group'] : []}>
          <MenuItem id="group" textValue={t('프로젝트로 묶기')} className="surface-item">
            {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label">{t('프로젝트로 묶기')}</Text></>}
          </MenuItem>
        </MenuSection>}
      </Menu></SurfacePopover>
    </MenuTrigger>
  </LayoutFocus></HeaderTools>;
}
