import { useLayoutEffect, useRef, useState } from 'react';
import { Dialog, DialogTrigger, ListBox, ListBoxItem, Popover } from 'react-aria-components';
import { t } from '../../../app/language';
import { Icon, IconButton, SmallLabelButton } from '../../../parts/controls';
import { focusVisible } from '../../../shell/ScreenRegion';
import { statusName } from '../../../shell/names';
import { statuses } from './model';
import '../goal-filter.css';

export function StatusFilter({ counts, selected, onChange }: {
  counts: ReadonlyMap<string, number>; selected: ReadonlySet<string>; onChange: (next: Set<string>) => void;
}) {
  const [open, setOpen] = useState(false), trigger = useRef<HTMLButtonElement>(null), wasOpen = useRef(false);
  const label = t('{0} 필터', t('상태'));
  useLayoutEffect(() => {
    if (wasOpen.current && !open) focusVisible(trigger.current);
    wasOpen.current = open;
  }, [open]);
  return <DialogTrigger isOpen={open} onOpenChange={setOpen}>
    <IconButton ref={trigger} icon="filter" label={label + (selected.size ? t(' · {0}개 선택', selected.size) : '')}
      aria-pressed={selected.size > 0} className="goal-filter-trigger" />
    <Popover isNonModal className="goal-filter-popover" placement="bottom start" offset={4} containerPadding={8}>
      <Dialog aria-label={label} className="goal-filter-dialog">
        <ListBox autoFocus="first" aria-label={t('{0} 필터 값', t('상태'))} className="goal-filter-options"
          selectionMode="multiple" selectionBehavior="toggle" selectedKeys={selected} escapeKeyBehavior="none"
          onSelectionChange={keys => onChange(new Set(keys === 'all' ? statuses : [...keys].map(String)))}>
          {statuses.map(status => <ListBoxItem key={status} id={status} textValue={statusName(status)} aria-label={statusName(status)}
            className="goal-filter-option" data-empty={!counts.get(status) || undefined}>
            {({ isSelected }) => <><span className="goal-filter-check" aria-hidden="true">{isSelected && <Icon name="check" />}</span>
              <span className="goal-filter-label">{statusName(status)}</span><small>{counts.get(status) ?? 0}</small></>}
          </ListBoxItem>)}
        </ListBox>
        <div className="goal-filter-actions"><SmallLabelButton onPress={() => onChange(new Set())}>{t('지우기')}</SmallLabelButton></div>
      </Dialog>
    </Popover>
  </DialogTrigger>;
}
