import { useState } from 'react';
import { useDataSelector } from '../../data';
import { useHistoryClock } from '../history/query';
import { Button as AriaButton, Header, ListBox, ListBoxItem, ListBoxSection, Select, SelectValue } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, IconButton, IconToggle, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { Menu, SurfacePopover } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn, TableGroup } from '../../parts/table';
import { useTablePreferences } from '../../parts/table/preferences';
import { roleName } from '../../shell/names';
import { Section, SaveState } from '../settings/fields';
import { useSettings } from '../settings/contract';
import { EffortSlider } from '../chat-models/EffortSlider';
import { effortDisplay } from '../chat-models/model-calc';
import { RoleOrder } from './RoleOrder';
import { useRoleReorder } from './useRoleReorder';
import { useRoleAccounts } from './RoleAccounts';
import { useModels, useRoleSettings } from './settings';
import { ability, entryDisplay, keyOf, optional, roleOptions, roleOrder, splitKey } from './model';
import type { Entry } from './model';
import { saveRole } from './saves';
import { Read } from './reading';

type RoleRow = { name: string; entry: Entry; index: number; count: number; openRequest: number; dragging: boolean; dropTarget: boolean };
const notes: Record<string, string> = { implementer: 'Task worktree에서 구현', reviewer: '독립 diff 검토', retro: '교훈 갱신 · 운영 회고 · 모델의 끄기를 선택하면 끄기', checker: '착륙 뒤 앱 확인 · 모델의 끄기를 선택하면 끄기', librarian: '프로젝트 위키 갱신 · 모델의 끄기를 선택하면 끄기' };
function ModelPick({ row, change }: { row: RoleRow; change: (entry: Entry | null) => void }) {
  const { live, providers } = useModels(), settings = useRoleSettings(), { controller } = useSettings();
  const [open, setOpen] = useState(!!row.openRequest), [request, setRequest] = useState(row.openRequest);
  if (request !== row.openRequest) { setRequest(row.openRequest); if (row.openRequest) setOpen(true); }
  const groups = roleOptions(providers, live, settings.roles ?? {}, settings.models_shown ?? []);
  const invalid = useRoleErrorIndex(row.name) === row.index;
  return <Select isOpen={open} onOpenChange={setOpen} className="role-model-select" aria-label={t('모델')} isInvalid={invalid} aria-describedby={invalid ? `role:${row.name}-error` : undefined} selectedKey={row.entry.provider ? keyOf(row.entry) : null}
    onSelectionChange={key => {
      if (key === 'off') { saveRole(controller, row.name, []); return; }
      if (key === null) return;
      const target = splitKey(String(key)), cap = ability(live, settings.models ?? {}, String(key));
      const fast = effortDisplay({ [target.provider]: [{ id: target.model, ...cap }] }, { ...target }).fast;
      change({ ...row.entry, ...target, service_tier: fast ? row.entry.service_tier || '' : '' });
    }}>
    <AriaButton className="role-model-trigger"><SelectValue>{row.entry.model || t('모델 선택')}</SelectValue></AriaButton>
    <SurfacePopover><ListBox className="surface-menu" aria-label={t('모델')}>
      {optional.includes(row.name) && <ListBoxItem id="off" textValue={t('끄기')} className="surface-item">{t('끄기')}</ListBoxItem>}
      {groups.filter(group => group.items.length).map(group => <ListBoxSection key={group.provider.id} id={group.provider.id}>
        <Header className="role-provider-head">{group.provider.name}</Header>
        {group.items.map(item => <ListBoxItem id={`${group.provider.id}:${item.id}`} key={item.id} textValue={item.id} className="surface-item">
          {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span>{item.id}{item.listed === false ? t(' (목록에 없음)') : ''}</>}
        </ListBoxItem>)}
      </ListBoxSection>)}
    </ListBox></SurfacePopover>
  </Select>;
}
function AccountState({ provider, now }: { provider: string; now: number }) {
  const accounts = useRoleAccounts();
  const rows = accounts.filter(account => account.provider === provider && account.connected);
  if (!rows.length) return null;
  if (rows.every(account => account.state === 'rejected')) return <StatusIndicator status="warn" label={t('거부됨')} />;
  if (rows.every(account => account.state === 'exhausted' && Date.parse(account.until ?? '') > now)) {
    const until = rows.map(account => account.until!).sort()[0];
    return <Read text={`${t('한도 소진')} · ${t('{0}까지', new Date(until).toLocaleString())}`} />;
  }
  return null;
}
function roleErrorIndex(
  draft: { phase: string; error: string; revertOnError?: boolean; payload: Record<string, unknown> } | undefined,
  name: string,
  entries: readonly Entry[] | undefined,
) {
  if (!draft || draft.phase !== 'error' || !entries) return undefined;
  const baseline = draft.revertOnError ? draft.payload.before : draft.payload.entries;
  if (JSON.stringify(baseline) !== JSON.stringify(entries)) return undefined;
  const match = draft.error.match(/roles\.(\w+)\[(\d+)\]/);
  if (match?.[1] !== name) return undefined;
  const index = Number(match[2]);
  const failed = draft.payload.entries as readonly Entry[] | undefined;
  if (index >= entries.length || (draft.revertOnError && failed?.length !== entries.length)) return undefined;
  return index;
}
function useRoleErrorIndex(name: string) {
  const { snapshot } = useSettings(), settings = useRoleSettings();
  return roleErrorIndex(snapshot.saves.get(`role:${name}`), name, settings.roles?.[name]);
}
function RoleFeedback({ name, index }: { name: string; index?: number }) {
  const named = useRoleErrorIndex(name);
  return named === index ? <SaveState id={`role:${name}`} /> : null;
}
function EntryCell({ row, ordered, edit, move }: { row: RoleRow; ordered: boolean; edit: (row: RoleRow, entry: Entry | null) => void; move: (row: RoleRow, to: number) => void }) {
  const failed = useRoleErrorIndex(row.name) === row.index;
  return <div className="role-entry" data-save-failed={failed || undefined} data-drag-source={row.dragging || undefined} data-drop-target={row.dropTarget || undefined} onKeyDownCapture={event => {
    if (event.altKey && ['ArrowUp', 'ArrowDown'].includes(event.key)) { event.preventDefault(); event.stopPropagation(); if (ordered) move(row, row.index + (event.key === 'ArrowUp' ? -1 : 1)); }
  }}><RoleOrder name={row.name} index={row.index} disabled={!ordered} move={to => move(row, to)} />
    <ModelPick row={row} change={entry => edit(row, entry)} /><RoleFeedback name={row.name} index={row.index} />
    <Menu label={t('순서')} trigger={<IconButton label={t('순서')} icon="more" />} items={[
      { id: 'up', label: t('위로'), isDisabled: !ordered || row.index === 0 },
      { id: 'down', label: t('아래로'), isDisabled: !ordered || row.index >= row.count - 1 },
      ...(row.count > 1 ? [{ id: 'delete', label: t('삭제'), danger: true }] : []),
    ]} onAction={key => key === 'delete' ? edit(row, null) : move(row, row.index + (key === 'up' ? -1 : 1))} />
  </div>;
}
export function RolesTable() {
  const { controller } = useSettings(), settings = useRoleSettings(), { live } = useModels();
  const roles = settings.roles ?? {}, visible = useDataSelector(state => state.visible), now = useHistoryClock(visible);
  const [adding, setAdding] = useState<{ name: string; index: number; seq: number } | null>(null);
  const add = (name: string) => {
    const entries = roles[name] ?? [];
    setAdding(previous => ({ name, index: entries.length, seq: (previous?.seq ?? 0) + 1 }));
    saveRole(controller, name, [...entries, { provider: '', model: '', effort: 'high', service_tier: '' }]);
  };
  const edit = (row: RoleRow, entry: Entry | null) => {
    const entries = [...roles[row.name] ?? []];
    if (entry) entries[row.index] = entry; else entries.splice(row.index, 1);
    saveRole(controller, row.name, entries);
  };
  function move(row: Pick<RoleRow, 'name' | 'index'>, to: number) {
    const entries = [...roles[row.name] ?? []];
    if (order || to < 0 || to >= entries.length || to === row.index) return;
    const [entry] = entries.splice(row.index, 1); entries.splice(to, 0, entry); saveRole(controller, row.name, entries);
    queueMicrotask(() => document.querySelector(`[data-role-order="${row.name}"][data-index="${to}"]`)?.parentElement?.querySelector<HTMLButtonElement>('.role-model-trigger')?.focus({ preventScroll: true }));
  }
  const columns: TableColumn<RoleRow>[] = [
    { id: 'order', label: t('순서'), minWidth: 64, sortValue: row => row.index, render: row => row.index + 1 },
    { id: 'model', label: t('모델'), minWidth: 230, rowHeader: true, sortValue: row => row.entry.model, render: row => <EntryCell row={row} ordered={!order}
      edit={edit} move={move} /> },
    { id: 'provider', label: 'provider', minWidth: 100, sortValue: row => row.entry.provider, render: row => row.entry.provider },
    { id: 'window', label: t('창'), minWidth: 110, sortValue: row => ability(live, settings.models ?? {}, keyOf(row.entry)).context_tokens,
      render: row => { const tokens = ability(live, settings.models ?? {}, keyOf(row.entry)).context_tokens; return tokens > 0 ? tokens.toLocaleString() : '—'; } },
    { id: 'efforts', label: t('강도'), minWidth: 240, sortValue: row => row.entry.effort, render: row => {
      const display = entryDisplay(settings.models ?? {}, row.entry);
      if (!display.levels.length || display.levels.length === 1 && display.levels[0] === row.entry.effort) return <Read text={[row.entry.effort, t(display.note)].filter(Boolean).join(' · ')} />;
      return <div className="role-effort"><EffortSlider display={display} value={row.entry.effort ?? ''} onCommit={index => edit(row, { ...row.entry, effort: display.levels[index] })} />{display.note && <Read text={t(display.note)} />}</div>;
    } },
    { id: 'fast', label: 'Fast', minWidth: 60, render: row => {
      const display = entryDisplay(live, row.entry);
      return display.fast ? <IconToggle label={t('빠른 모드')} icon="zap" isSelected={display.fastOn}
        onChange={on => edit(row, { ...row.entry, service_tier: on ? display.fast!.id : 'default' })} /> : '—';
    } },
    { id: 'state', label: t('상태'), minWidth: 140, render: row => <AccountState provider={row.entry.provider} now={now} /> },
  ];
  const config = { columns, widthKey: 'roles', room: 'model', saved: ['model', 'provider', 'window', 'efforts', 'state'] };
  const { order } = useTablePreferences(config);
  const { root: reorderRef, preview, handlers } = useRoleReorder(!order, (name, index, to) => move({ name, index }, to));
  const items = roleOrder.map(name => {
    const entries = roles[name] ?? [], list = entries.length ? entries : [{ provider: '', model: '', effort: 'high', service_tier: '' } as const];
    return { type: 'group', id: name, label: roleName(name), count: entries.length,
      actions: <><Read text={t(notes[name])} />{settings.roles_inherited?.[name] && <Read text={t('{0} 설정을 따름', roleName(settings.roles_inherited[name]))} />}
        {!entries.length && optional.includes(name) && <span>{t('꺼짐')}</span>}<RoleFeedback name={name} />
        <IconButton label={t('모델 추가')} icon="plus" onPress={() => add(name)} /></>,
      rows: list.map((entry, index) => ({ id: `${name}:${index}`, textValue: entry.model || t('모델 선택'), value: { name, entry, index, count: entries.length, openRequest: adding?.name === name && adding.index === index ? adding.seq : 0,
        dragging: preview?.name === name && preview.from === index, dropTarget: preview?.name === name && preview.to === index } })),
    } satisfies TableGroup<RoleRow>;
  });
  return <div ref={reorderRef} className="roles-table-section" {...handlers}><Section id="roles-card" title={t('역할별 모델')} description={t('역할마다 쓸 모델과 대체 순서를 고릅니다. 변경은 다음 run부터 적용됩니다.')}>
    <DataTable {...config} label={t('역할별 모델')} items={items} />
    <SmallLabelButton onPress={() => { void controller.refresh(); }}>{t('새로고침')}</SmallLabelButton>
  </Section></div>;
}
