import { useState } from 'react';
import { Focusable } from 'react-aria';
import { Autocomplete, Dialog, DialogTrigger, Input, ListBox, ListBoxItem, TextField } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, IconButton, SmallLabelButton } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import type { GoalOption } from './types';

export function GoalFilter({ label, options, selected, onChange }: {
  label: string; options: readonly GoalOption[]; selected: ReadonlyMap<string, string>;
  onChange: (next: ReadonlyMap<string, string>) => void;
}) {
  const merged = new Map(options.map(option => [option.value, option]));
  selected.forEach((label, value) => { if (!merged.has(value)) merged.set(value, { value, label, count: 0 }); });
  const title = t('{0} 필터', label);
  return <DialogTrigger>
    <IconButton icon="filter" label={title + (selected.size ? t(' · {0}개 선택', selected.size) : '')}
      aria-pressed={selected.size > 0} />
    <SurfacePopover><Dialog aria-label={title} className="surface-popover-dialog">
      <FilterList label={label} options={[...merged.values()]} selected={selected} onChange={onChange} />
    </Dialog></SurfacePopover>
  </DialogTrigger>;
}
function FilterList({ label, options, selected, onChange }: {
  label: string; options: readonly GoalOption[]; selected: ReadonlyMap<string, string>;
  onChange: (next: ReadonlyMap<string, string>) => void;
}) {
  const [query, setQuery] = useState('');
  return <div className="history-filter">
    <Autocomplete inputValue={query} onInputChange={setQuery} disableAutoFocusFirst
      filter={(text, input) => text.toLowerCase().includes(input.toLowerCase())}>
      <TextField aria-label={t('{0} 필터 값 찾기', label)}>
        <Focusable autoFocus><Input className="control-input" role="combobox" aria-expanded="true" aria-haspopup="listbox" /></Focusable>
      </TextField>
      <ListBox aria-label={t('{0} 필터 값', label)} className="history-options" items={options}
        selectionMode="multiple" selectionBehavior="toggle" escapeKeyBehavior="none"
        selectedKeys={[...selected.keys()].map(encodeURIComponent)} onSelectionChange={keys => {
          const values = keys === 'all' ? options.map(option => option.value) : [...keys].map(key => decodeURIComponent(String(key)));
          onChange(new Map(values.map(value => [value, mergedLabel(value, options, selected)])));
        }}>
        {option => <ListBoxItem id={encodeURIComponent(option.value)} textValue={option.label} className="history-option"
          data-zero={option.count === 0 || undefined}>
          {({ isSelected }) => <><span aria-hidden="true">{isSelected && <Icon name="check" />}</span>
            <span>{option.label}</span><small>{option.count}</small></>}
        </ListBoxItem>}
      </ListBox>
    </Autocomplete>
    <SmallLabelButton onPress={() => onChange(new Map())}>{t('지우기')}</SmallLabelButton>
  </div>;
}
function mergedLabel(value: string, options: readonly GoalOption[], selected: ReadonlyMap<string, string>) {
  return options.find(option => option.value === value)?.label ?? selected.get(value) ?? value;
}
