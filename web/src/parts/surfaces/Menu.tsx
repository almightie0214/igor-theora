import type { ReactElement, ReactNode } from 'react';
import {
  MenuTrigger, Menu as AriaMenu, MenuItem, Popover as AriaPopover, DialogTrigger,
  Dialog, Select, SelectValue, ListBox, ListBoxItem, Label, Text,
} from 'react-aria-components';
import type { Key, PopoverProps, Selection } from 'react-aria-components';
import { Button, Icon } from '../controls';
import './surfaces.css';

/** Position, collision handling, dismissal and focus restoration belong to React Aria. */
export function SurfacePopover(props: PopoverProps) {
  return <AriaPopover placement="bottom end" offset={4} containerPadding={8} maxHeight={360} {...props}
    className={`surface-popover ${typeof props.className === 'string' ? props.className : ''}`} />;
}
export type MenuOption = {
  id: string; label: string; description?: string; isDisabled?: boolean; danger?: boolean;
};
export function Menu({ trigger, label, items, onAction, selectedKeys, onSelectionChange,
  selectionMode = 'none' }: {
  trigger: ReactElement; label: string; items: readonly MenuOption[];
  onAction?: (key: Key) => void; selectedKeys?: Iterable<Key>;
  onSelectionChange?: (keys: Selection) => void; selectionMode?: 'none' | 'single' | 'multiple';
}) {
  return <MenuTrigger>
    {trigger}
    <SurfacePopover>
      {/* The explicit name wins over MenuTrigger's inherited aria-labelledby. */}
      <AriaMenu aria-label={label} aria-labelledby="" className="surface-menu" items={items}
        onAction={onAction} selectionMode={selectionMode} selectedKeys={selectedKeys}
        onSelectionChange={onSelectionChange} disabledKeys={items.filter(item => item.isDisabled).map(item => item.id)}>
        {item => <MenuItem id={item.id} textValue={item.label} className="surface-item" data-danger={item.danger}>
          {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span>
            <Text slot="label" className="surface-label">{item.label}</Text>
            {item.description && <Text slot="description" className="surface-description">{item.description}</Text>}</>}
        </MenuItem>}
      </AriaMenu>
    </SurfacePopover>
  </MenuTrigger>;
}
export function Popover({ trigger, title, children }: {
  trigger: ReactElement; title: string; children: ReactNode;
}) {
  return <DialogTrigger>{trigger}<SurfacePopover><Dialog className="surface-popover-dialog" aria-label={title}>
    {children}
  </Dialog></SurfacePopover></DialogTrigger>;
}
export function SelectionList({ label, items, selectedKey, onSelectionChange, isDisabled }: {
  label: string; items: readonly MenuOption[]; selectedKey: Key | null;
  onSelectionChange: (key: Key | null) => void; isDisabled?: boolean;
}) {
  return <Select className="surface-select" selectedKey={selectedKey} onSelectionChange={onSelectionChange}
    isDisabled={isDisabled} disabledKeys={items.filter(item => item.isDisabled).map(item => item.id)}>
    <Label>{label}</Label>
    <Button><SelectValue /><Icon name="down" /></Button>
    <SurfacePopover>
      <ListBox className="surface-menu" items={items}>
        {item => <ListBoxItem id={item.id} textValue={item.label} className="surface-item">
          {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span>
            <Text slot="label" className="surface-label">{item.label}</Text>
            {item.description && <Text slot="description" className="surface-description">{item.description}</Text>}</>}
        </ListBoxItem>}
      </ListBox>
    </SurfacePopover>
  </Select>;
}
