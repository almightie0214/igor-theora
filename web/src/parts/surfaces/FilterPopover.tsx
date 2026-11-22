import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Focusable } from 'react-aria';
import { Autocomplete, Dialog, DialogTrigger, Input, ListBox, ListBoxItem, Popover, TextField } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, IconButton, SmallLabelButton } from '../controls';
import './surfaces.css';

export type FilterOption = { readonly id: string; readonly label: string; readonly count: number };
export type FilterPopoverProps = {
  readonly label: string;
  readonly options: readonly FilterOption[];
  readonly selected: ReadonlySet<string>;
  readonly onChange: (selected: Set<string>) => void;
  readonly searchable?: boolean;
};

const matches = (label: string, query: string) => label.toLowerCase().includes(query.toLowerCase());

function focusIfVisible(node: HTMLElement | null) {
  if (!node?.isConnected || node.closest('[hidden],[inert]') || node.matches(':disabled')) return;
  if (!node.checkVisibility({ visibilityProperty: true })) return;
  node.focus({ preventScroll: true });
}

/** Shared multi-select column filter popover used by board and history tables. */
export function FilterPopover({ label, options, selected, onChange, searchable = true }: FilterPopoverProps) {
  const title = t('{0} 필터', label);
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLSpanElement>(null), trigger = useRef<HTMLButtonElement>(null), wasOpen = useRef(false);
  useEffect(() => {
    const node = anchor.current;
    if (!node) return;
    // Prevent an enclosing React Aria Table collection from intercepting FocusScope restore.
    const stopRestore = (event: Event) => event.stopPropagation();
    node.addEventListener('react-aria-focus-scope-restore', stopRestore);
    return () => node.removeEventListener('react-aria-focus-scope-restore', stopRestore);
  }, []);
  useLayoutEffect(() => {
    // Empty collections may consume Aria's restore target; the live header trigger survives.
    if (wasOpen.current && !open) focusIfVisible(trigger.current);
    wasOpen.current = open;
  }, [open]);
  // Stop synthetic focus bubbling so an enclosing Table collection cannot steal header trigger focus to a body row.
  return <span ref={anchor} className="surface-filter" onFocus={event => event.stopPropagation()}>
    <DialogTrigger isOpen={open} onOpenChange={setOpen}>
      <IconButton ref={trigger} icon="filter" label={title + (selected.size ? t(' · {0}개 선택', selected.size) : '')}
        aria-pressed={selected.size > 0} className="surface-filter-trigger" />
      <Popover isNonModal className="surface-filter-popover" placement="bottom start" offset={4} containerPadding={8}>
        <Dialog aria-label={title} className="surface-filter-dialog">
          {searchable
            ? <SearchableList label={label} options={options} selected={selected} onChange={onChange} />
            : <OptionList label={label} options={options} selected={selected} onChange={onChange} autoFocusFirst />}
          <div className="surface-filter-actions">
            <SmallLabelButton onPress={() => onChange(new Set())}>{t('지우기')}</SmallLabelButton>
          </div>
        </Dialog>
      </Popover>
    </DialogTrigger>
  </span>;
}

function SearchableList({ label, options, selected, onChange }: {
  label: string; options: readonly FilterOption[]; selected: ReadonlySet<string>; onChange: (selected: Set<string>) => void;
}) {
  const [query, setQuery] = useState('');
  return <Autocomplete inputValue={query} onInputChange={setQuery} filter={matches} disableAutoFocusFirst>
    <TextField aria-label={t('{0} 필터 값 찾기', label)} className="surface-filter-search">
      <Focusable autoFocus><Input role="combobox" aria-expanded="true" aria-haspopup="listbox" className="surface-filter-input" /></Focusable>
    </TextField>
    <OptionList label={label} options={options} selected={selected} onChange={onChange} />
  </Autocomplete>;
}

function OptionList({ label, options, selected, onChange, autoFocusFirst }: {
  label: string; options: readonly FilterOption[]; selected: ReadonlySet<string>;
  onChange: (selected: Set<string>) => void; autoFocusFirst?: boolean;
}) {
  // Keep compound model keys intact externally; encode punctuation for collection DOM identities.
  return <ListBox autoFocus={autoFocusFirst ? 'first' : undefined} aria-label={t('{0} 필터 값', label)}
    className="surface-filter-options" items={options} selectionMode="multiple" selectionBehavior="toggle"
    selectedKeys={[...selected].map(encodeURIComponent)} escapeKeyBehavior="none"
    onSelectionChange={keys => onChange(new Set(keys === 'all'
      ? options.map(option => option.id) : [...keys].map(key => decodeURIComponent(String(key)))))}
    renderEmptyState={() => <span className="surface-filter-empty">{t('{0}개', 0)}</span>}>
    {option => <ListBoxItem id={encodeURIComponent(option.id)} textValue={option.label} aria-label={option.label}
      className="surface-filter-option" data-empty={option.count === 0 || undefined}>
      {({ isSelected }) => <>
        <span className="surface-filter-check" aria-hidden="true">{isSelected && <Icon name="check" />}</span>
        <span className="surface-filter-label" title={option.label}>{option.label}</span>
        <small>{option.count}</small>
      </>}
    </ListBoxItem>}
  </ListBox>;
}
