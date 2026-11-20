import { useLayoutEffect, useRef, useState } from 'react';
import { Focusable } from 'react-aria';
import { Autocomplete, Dialog, DialogTrigger, Input, ListBox, ListBoxItem, Popover, TextField } from 'react-aria-components';
import { Check } from 'lucide-react';
import { t } from '../../app/language';
import { IconButton, SmallLabelButton } from '../../parts/controls';
import { goalKey, goalLabel } from './model';
import type { BoardTask, Project } from './model';
import { focusVisible } from '../../shell/ScreenRegion';
import './goal-filter.css';

type GoalOption = { id: string; label: string; count: number };
export type GoalFilterProps = {
  /** Rows after project, search and other column filters, but before this Goal filter. */
  tasks: readonly BoardTask[];
  selected: ReadonlySet<string>;
  onChange: (selected: Set<string>) => void;
  projects?: readonly Project[];
};
const noProjects: readonly Project[] = [];
const matches = (label: string, query: string) => label.toLowerCase().includes(query.toLowerCase());

function goalOptions(tasks: readonly BoardTask[], projects: readonly Project[]) {
  const options = new Map<string, GoalOption>();
  for (const task of tasks) {
    const goal = { project: task.project, id: task.goal, seq: task.goal_seq };
    const id = goalKey(goal), existing = options.get(id);
    if (existing) existing.count++;
    else options.set(id, { id, label: goalLabel(goal, projects) + (task.goal_title ? ' | ' + task.goal_title : ''), count: 1 });
  }
  return [...options.values()];
}

export function GoalFilter({ tasks, selected, onChange, projects = noProjects }: GoalFilterProps) {
  // Keep labels of selected values even when the source rows disappear, without retaining stale counts.
  const [snapshot, setSnapshot] = useState(() => ({ tasks, projects, options: goalOptions(tasks, projects) }));
  let options = snapshot.options;
  if (snapshot.tasks !== tasks || snapshot.projects !== projects) {
    options = goalOptions(tasks, projects);
    const present = new Set(options.map(option => option.id));
    options.push(...snapshot.options.filter(option => selected.has(option.id) && !present.has(option.id))
      .map(option => ({ ...option, count: 0 })));
    setSnapshot({ tasks, projects, options });
  }
  options = options.filter(option => option.count > 0 || selected.has(option.id));
  const label = t('{0} 필터', 'Goal');
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null), wasOpen = useRef(false);
  useLayoutEffect(() => {
    // Empty collections may consume Aria's restore target; the live header survives.
    if (wasOpen.current && !open) focusVisible(trigger.current);
    wasOpen.current = open;
  }, [open]);
  return <DialogTrigger isOpen={open} onOpenChange={setOpen}>
    <IconButton ref={trigger} icon="filter" label={label + (selected.size ? t(' · {0}개 선택', selected.size) : '')}
      aria-pressed={selected.size > 0} className="goal-filter-trigger" />
    <Popover isNonModal className="goal-filter-popover" placement="bottom start" offset={4} containerPadding={8}>
      <Dialog aria-label={label} className="goal-filter-dialog">
        <GoalFilterList options={options} selected={selected} onChange={onChange} />
      </Dialog>
    </Popover>
  </DialogTrigger>;
}

function GoalFilterList({ options, selected, onChange }: {
  options: readonly GoalOption[]; selected: ReadonlySet<string>;
  onChange: GoalFilterProps['onChange'];
}) {
  const [query, setQuery] = useState('');
  return <>
    <Autocomplete inputValue={query} onInputChange={setQuery} filter={matches} disableAutoFocusFirst>
      <TextField aria-label={t('{0} 필터 값 찾기', 'Goal')} className="goal-filter-search">
        <Focusable autoFocus><Input role="combobox" aria-expanded="true" aria-haspopup="listbox" className="goal-filter-input" /></Focusable>
      </TextField>
      {/* Keep compound model keys intact externally; encode punctuation for collection DOM identities. */}
      <ListBox aria-label={t('{0} 필터 값', 'Goal')} className="goal-filter-options" items={options}
        selectionMode="multiple" selectionBehavior="toggle" selectedKeys={[...selected].map(encodeURIComponent)} escapeKeyBehavior="none"
        onSelectionChange={keys => onChange(new Set(keys === 'all'
          ? options.map(option => option.id) : [...keys].map(key => decodeURIComponent(String(key)))))}
        renderEmptyState={() => <span className="goal-filter-empty">{t('{0}개', 0)}</span>}>
        {option => <ListBoxItem id={encodeURIComponent(option.id)} textValue={option.label} aria-label={option.label}
          className="goal-filter-option" data-empty={option.count === 0 || undefined}>
          {({ isSelected }) => <>
            <span className="goal-filter-check" aria-hidden="true">{isSelected && <Check size={16} />}</span>
            <span className="goal-filter-label" title={option.label}>{option.label}</span><small>{option.count}</small>
          </>}
        </ListBoxItem>}
      </ListBox>
    </Autocomplete>
    <div className="goal-filter-actions"><SmallLabelButton onPress={() => onChange(new Set())}>{t('지우기')}</SmallLabelButton></div>
  </>;
}
