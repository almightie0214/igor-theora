import type { Ref } from 'react';
import { Select, SelectValue, Label, ListBox, ListBoxItem } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, Icon } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import { actions } from './recognition';
import { actionNames } from './labels';

// The shared SelectionList has no localized empty value or invalid-field contract.
export function ActionSelect({ value, onChange, error, button }: {
  value: string; onChange: (value: string) => void; error: boolean; button: Ref<HTMLButtonElement>;
}) {
  return <Select className="surface-select" selectedKey={value || null} onSelectionChange={key => onChange(String(key ?? ''))} isInvalid={error}>
    <Label>{t('기능')}</Label><Button ref={button} aria-describedby={error ? 'gesture-error' : undefined}>
      <SelectValue>{({ isPlaceholder, selectedText }) => isPlaceholder ? t('기능을 선택하세요.') : selectedText}</SelectValue><Icon name="down" /></Button>
    <SurfacePopover><ListBox className="surface-menu">{actions.map(id =>
      <ListBoxItem key={id} id={id} textValue={actionNames()[id]} className="surface-item">{({ isSelected }) =>
        <><span className="surface-check">{isSelected && <Icon name="check" />}</span><span className="surface-label">{actionNames()[id]}</span></>}</ListBoxItem>)}
    </ListBox></SurfacePopover>
  </Select>;
}
