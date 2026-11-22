import { FilterPopover } from '../../parts/surfaces';
import type { GoalOption } from './types';

export function GoalFilter({ label, options, selected, onChange }: {
  label: string; options: readonly GoalOption[]; selected: ReadonlyMap<string, string>;
  onChange: (next: ReadonlyMap<string, string>) => void;
}) {
  const merged = new Map(options.map(option => [option.value, { id: option.value, label: option.label, count: option.count }]));
  selected.forEach((text, value) => { if (!merged.has(value)) merged.set(value, { id: value, label: text, count: 0 }); });
  const list = [...merged.values()];
  return <FilterPopover label={label} options={list} selected={new Set(selected.keys())} onChange={keys => {
    onChange(new Map([...keys].map(value => [value, merged.get(value)?.label ?? selected.get(value) ?? value])));
  }} />;
}
