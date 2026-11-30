import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent, RefObject } from 'react';
import { Dialog, DialogTrigger } from 'react-aria-components';
import { Card } from '@astryxdesign/core/Card';
import { Table, useTableColumnResize, useTableSortable } from '@astryxdesign/core/Table';
import type { TablePlugin, TableSortState } from '@astryxdesign/core/Table';
import { Text } from '@astryxdesign/core/Text';
import { TextInput } from '@astryxdesign/core/TextInput';
import type { WorkspaceGroup } from '../../app/address';
import { t } from '../../app/language';
import { useHeaderWidth } from '../../header/fit';
import { HeaderBarPortal } from '../../header/HeaderTools';
import { PortalSlot, PreservedFocus, SlotHost } from '../../header/slots';
import { Button, Icon, IconButton } from '../../parts/controls';
import { Callout, SurfacePopover } from '../../parts/surfaces';
import { compareValues } from '../../parts/table/order';
import { useTablePreferences } from '../../parts/table/preferences';
import { useMedia } from '../../shell/environment';
import { LayoutFocus, layoutTarget } from '../../shell/LayoutFocus';
import type { LayoutFocusSnapshot } from '../../shell/LayoutFocus';
import { goalItemId, listGroups, recentUnconfirmed } from './GoalList';
import { groupColumns, groupRow, groupWidthConfig, sizedColumns } from './groupTableColumns';
import type { GroupRow, TitleCellReorder } from './groupTableColumns';
import { projectDisplayName } from './projectExpand';
import { useWorkspaceReorder } from './reorder';
import type { ReorderRowSpec } from './reorder';
import { goalOrderFor, useWorkspaceOrder } from './summary';
import type { WorkspaceOrderSnapshot } from './summary';
import type { WorkspaceItem, WorkspaceModel } from './types';
import { mergeOrder, orderByKeys } from './viewOrder';

const GROUP_SEARCH_FOLD_WIDTH = 560;

function matchesQuery(row: GroupRow, needle: string) {
  if (!needle) return true;
  const rawId = row.item.target.kind === 'goal' ? row.item.target.goal.toLowerCase() : '';
  return row.number.toLowerCase().includes(needle) || rawId.includes(needle) || row.title.toLowerCase().includes(needle);
}

function orderActiveGroupItems(
  items: readonly WorkspaceItem[],
  project: string,
  order: WorkspaceOrderSnapshot,
): readonly WorkspaceItem[] {
  if (project) return orderByKeys(items, goalItemId, goalOrderFor(order, project));
  const byProject = new Map<string, WorkspaceItem[]>();
  for (const item of items) {
    const list = byProject.get(item.target.project) ?? [];
    list.push(item);
    byProject.set(item.target.project, list);
  }
  const projectIds = mergeOrder(order.projects, [...byProject.keys()]);
  return projectIds.flatMap(projectId => orderByKeys(byProject.get(projectId) ?? [], goalItemId, goalOrderFor(order, projectId)));
}

function buildActiveReorderSpecs(
  items: readonly WorkspaceItem[],
  setGoalOrder: (projectId: string, next: readonly string[]) => void,
): ReadonlyMap<string, ReorderRowSpec> {
  const byProject = new Map<string, WorkspaceItem[]>();
  for (const item of items) {
    const list = byProject.get(item.target.project) ?? [];
    list.push(item);
    byProject.set(item.target.project, list);
  }
  const specs = new Map<string, ReorderRowSpec>();
  for (const [projectId, groupItems] of byProject) {
    const keys = groupItems.map(goalItemId);
    const groupId = `goals:${projectId}`;
    for (const item of groupItems) {
      specs.set(encodeURIComponent(item.key), {
        groupId,
        itemKey: goalItemId(item),
        visibleKeys: keys,
        allKeys: keys,
        onCommit: next => setGoalOrder(projectId, next),
      });
    }
  }
  return specs;
}

type RecentStatus = { loading: boolean; failed: boolean; details: string[]; unconfirmed: boolean };

function recentStatus(model: WorkspaceModel): RecentStatus {
  let loading = false;
  let failed = false;
  const details: string[] = [];
  for (const { snapshot, finished, finishedGoals } of model.coverage) {
    if (!snapshot) continue;
    if (!finished) {
      if ((finishedGoals ?? 0) > 0) loading = true;
      continue;
    }
    for (const read of [finished.heads, finished.history]) {
      if (read.phase === 'loading' || read.phase === 'unread') loading = true;
      if (read.phase === 'error') {
        failed = true;
        if (read.error && !details.includes(read.error)) details.push(read.error);
      }
    }
  }
  return { loading, failed, details, unconfirmed: recentUnconfirmed(model) };
}

function groupEmptyState({ group, model, recent, hasItems, needle, onClear }: {
  group: WorkspaceGroup;
  model: WorkspaceModel;
  recent: RecentStatus;
  hasItems: boolean;
  needle: string;
  onClear: () => void;
}) {
  if (model.loading || (group === 'recent' && recent.loading)) {
    return <p className="workspace-loading" role="status">{t('불러오는 중')}</p>;
  }
  if (group === 'recent' && recent.unconfirmed) {
    return (
      <p role="status">
        {t('최근 활동 미확인')}
        {needle && hasItems && <> <Button onPress={onClear}>{t('필터 지우기')}</Button></>}
      </p>
    );
  }
  if (model.failed) {
    if (needle && hasItems) {
      return (
        <p role="status">
          {t('일부 자료 미확인')}{' '}
          <Button onPress={onClear}>{t('필터 지우기')}</Button>
        </p>
      );
    }
    return <p role="status">{t('불러온 Goal이 없습니다.')}</p>;
  }
  if (needle) {
    return (
      <p role="status">
        {t('일치하는 항목이 없습니다.')}{' '}
        <Button onPress={onClear}>{t('필터 지우기')}</Button>
      </p>
    );
  }
  return <p role="status">{t('Goal이 없습니다.')}</p>;
}

function groupFailure(group: WorkspaceGroup, model: WorkspaceModel, recent: RecentStatus) {
  const active = model.failed || (group === 'recent' && recent.failed);
  const extras = group === 'recent' ? recent.details.filter(detail => !model.failureDetail.includes(detail)) : [];
  const detail = [model.failureDetail, ...extras].filter(Boolean).join(' · ');
  return { active, detail };
}

function useGroupSearchFold(
  barRef: RefObject<HTMLElement | null>,
  searchSlot: HTMLElement,
  onSearchOpenChange: (open: boolean) => void,
) {
  const phone = useMedia('(width < 760px)');
  const prevFolded = useRef(phone || window.innerWidth < GROUP_SEARCH_FOLD_WIDTH);
  const barWidth = useHeaderWidth(barRef, next => {
    const nextFolded = window.matchMedia('(width < 760px)').matches || next < GROUP_SEARCH_FOLD_WIDTH;
    const wasFolded = prevFolded.current;
    prevFolded.current = nextFolded;
    if (!nextFolded && wasFolded) onSearchOpenChange(false);
    if (nextFolded && !wasFolded && searchSlot.contains(document.activeElement)) onSearchOpenChange(true);
  });
  const folded = phone || barWidth < GROUP_SEARCH_FOLD_WIDTH;
  useEffect(() => {
    if (!folded) onSearchOpenChange(false);
  }, [folded, onSearchOpenChange]);
  return folded;
}

function FoldedSearchDialog({ slot, onClosed }: { slot: HTMLElement; onClosed: () => void }) {
  const closed = useRef(onClosed);
  useEffect(() => { closed.current = onClosed; });
  useEffect(() => () => closed.current(), []);
  return (
    <Dialog className="surface-popover-dialog" aria-label={t('번호·제목 찾기')}>
      <SlotHost node={slot} className="workspace-group-search-host" />
    </Dialog>
  );
}

function GroupSearch({ slot, inputRef, folded, filtered, isOpen, onOpenChange }: {
  slot: HTMLElement;
  inputRef: RefObject<HTMLInputElement | null>;
  folded: boolean;
  filtered: boolean;
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const pending = useRef(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const foldedRef = useRef(folded);
  const restoreFrame = useRef(0);
  useEffect(() => { foldedRef.current = folded; }, [folded]);
  useEffect(() => () => { if (restoreFrame.current) cancelAnimationFrame(restoreFrame.current); }, []);
  const openWithFocus = (open: boolean) => {
    if (open) {
      if (restoreFrame.current) { cancelAnimationFrame(restoreFrame.current); restoreFrame.current = 0; }
      pending.current = true;
    }
    onOpenChange(open);
  };
  const restoreTrigger = () => {
    if (restoreFrame.current) cancelAnimationFrame(restoreFrame.current);
    restoreFrame.current = requestAnimationFrame(() => {
      restoreFrame.current = 0;
      if (!foldedRef.current) return;
      if (document.activeElement === document.body || !document.activeElement) {
        triggerRef.current?.focus({ preventScroll: true });
      }
    });
  };
  useEffect(() => {
    if (folded && isOpen && pending.current) {
      pending.current = false;
      if (!slot.contains(document.activeElement)) inputRef.current?.focus({ preventScroll: true });
    }
  }, [folded, isOpen, slot, inputRef]);
  if (!folded) return <SlotHost node={slot} className="workspace-group-search-host" />;
  return (
    <DialogTrigger isOpen={isOpen} onOpenChange={openWithFocus}>
      <IconButton
        ref={triggerRef}
        className="workspace-group-search-trigger"
        data-layout-focus="group-search"
        data-filtered={filtered || undefined}
        icon="search"
        label={t('번호·제목 찾기')}
      />
      <SurfacePopover>
        <FoldedSearchDialog slot={slot} onClosed={restoreTrigger} />
      </SurfacePopover>
    </DialogTrigger>
  );
}

function groupBarFocus(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  if (!saved.key.startsWith('group-search')) return null;
  return root.querySelector<HTMLInputElement>('.workspace-group-search input')
    ?? layoutTarget(root, 'group-search');
}

/** First body row: the shown count and the search field, which folds into a popover when narrow. */
function GroupTableBar({ count, query, onQueryChange, searchOpen, onSearchOpenChange }: {
  count: number;
  query: string;
  onQueryChange: (value: string) => void;
  searchOpen: boolean;
  onSearchOpenChange: (open: boolean) => void;
}) {
  const barRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const [searchSlot] = useState(() => document.createElement('div'));
  const folded = useGroupSearchFold(barRef, searchSlot, onSearchOpenChange);
  const pendingRestore = useRef<(() => void) | null>(null);
  useEffect(() => {
    const restore = pendingRestore.current;
    pendingRestore.current = null;
    restore?.();
  });
  return (
    <LayoutFocus mode={`${folded}`} resolve={groupBarFocus}>
      <PreservedFocus mode={`${folded}`} slots={[searchSlot]} onRestore={fn => { pendingRestore.current = fn; }}>
        <PortalSlot slot={searchSlot}>
          <div
            className="workspace-group-search"
            data-layout-focus="group-search-field"
            onKeyDown={event => {
              if (!folded || event.key !== 'Escape' || event.isDefaultPrevented()) return;
              event.preventDefault();
              searchSlot.parentElement?.dispatchEvent(
                new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true }),
              );
            }}
          >
            <TextInput
              ref={searchRef}
              type="search"
              label={t('번호·제목 찾기')}
              isLabelHidden
              placeholder={t('번호·제목 찾기')}
              size="sm"
              width={240}
              startIcon={<Icon name="search" />}
              hasClear
              value={query}
              onChange={onQueryChange}
            />
          </div>
        </PortalSlot>
        <div className="workspace-group-bar" ref={barRef}>
          <Text color="secondary">{t('{0}개', count)}</Text>
          <GroupSearch
            slot={searchSlot}
            inputRef={searchRef}
            folded={folded}
            filtered={Boolean(query.trim())}
            isOpen={searchOpen}
            onOpenChange={onSearchOpenChange}
          />
        </div>
      </PreservedFocus>
    </LayoutFocus>
  );
}

function lookupRowSpec(
  target: EventTarget | null,
  specs: ReadonlyMap<string, ReorderRowSpec>,
  ignoreHeader: boolean,
): ReorderRowSpec | undefined {
  const element = target instanceof Element ? target : null;
  if (!element) return undefined;
  if (ignoreHeader && element.closest('thead')) return undefined;
  const row = element.closest<HTMLElement>('tbody tr[data-key]');
  return row?.dataset.key ? specs.get(row.dataset.key) : undefined;
}

function useGroupTableReorder(
  group: WorkspaceGroup,
  items: readonly WorkspaceItem[],
  project: string,
  locked: boolean,
  tableRef: RefObject<HTMLDivElement | null>,
) {
  const touchLayout = useMedia('(hover: none), (pointer: coarse)');
  const reorder = useWorkspaceReorder(tableRef, touchLayout);
  const { order, setGoalOrder } = useWorkspaceOrder();
  const activeGroup = group === 'active';
  const orderedItems = useMemo(
    () => (activeGroup ? orderActiveGroupItems(items, project, order) : items),
    [activeGroup, items, project, order],
  );
  const canReorder = activeGroup && !locked;
  const specsByRowId = useMemo(
    () => (canReorder ? buildActiveReorderSpecs(orderedItems, setGoalOrder) : new Map<string, ReorderRowSpec>()),
    [canReorder, orderedItems, setGoalOrder],
  );
  const titleReorder = useMemo<TitleCellReorder | undefined>(
    () => (activeGroup ? { enabled: canReorder, touchLayout: reorder.touchLayout, drag: reorder.drag } : undefined),
    [activeGroup, canReorder, reorder.touchLayout, reorder.drag],
  );
  const onPointerDownCapture = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!canReorder) return;
    const spec = lookupRowSpec(event.target, specsByRowId, true);
    if (spec) reorder.beginPointer(event, spec);
  };
  const onKeyDownCapture = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (!canReorder) return;
    const spec = lookupRowSpec(event.target, specsByRowId, false);
    if (spec) reorder.handleKeyDown(event, spec);
  };
  return {
    orderedItems,
    titleReorder,
    reordering: Boolean(reorder.drag),
    consumeDragged: reorder.consumeDragged,
    onPointerDownCapture,
    onKeyDownCapture,
  };
}

/** Marks each body row with its key so reorder delegation finds rows the way the side list finds its items. */
const rowKeyPlugin: TablePlugin<GroupRow> = {
  rowModel: 'flat',
  transformBodyRow: (props, row) => ({
    ...props,
    htmlProps: { ...props.htmlProps, ...{ 'data-key': row.id } },
  }),
};

/** Sort order lives in the shell's table preferences (cleared on project change); widths keep the saved storage key. */
function useGroupTablePlugins(widthKey: string, allProjects: boolean) {
  const config = useMemo(() => groupWidthConfig(widthKey, allProjects), [widthKey, allProjects]);
  const { preferences, widths, order } = useTablePreferences(config);
  const sort = useMemo<TableSortState>(
    () => (order ? [{ sortKey: String(order.column), direction: order.direction }] : []),
    [order],
  );
  const sortPlugin = useTableSortable<GroupRow>({
    sort,
    onSortChange: next => preferences.setOrder(config, next[0] ? { column: next[0].sortKey, direction: next[0].direction } : undefined),
  });
  const columnWidths = useMemo(
    () => Object.fromEntries(Object.entries(widths).filter(([key]) => config.saved.includes(key))),
    [widths, config],
  );
  const sizes = useMemo(() => sizedColumns(allProjects), [allProjects]);
  const resizePlugin = useTableColumnResize<GroupRow>({
    columns: sizes,
    columnWidths,
    onColumnResizeEnd: updates => preferences.setWidths(config, { ...widths, ...updates }),
  });
  const plugins = useMemo(
    () => ({ sort: sortPlugin, resize: resizePlugin, rowKey: rowKeyPlugin }),
    [sortPlugin, resizePlugin],
  );
  return { sort, plugins };
}

function sortRows(rows: GroupRow[], sort: TableSortState): GroupRow[] {
  const entry = sort[0];
  if (!entry) return rows;
  const key = entry.sortKey as keyof GroupRow;
  const sign = entry.direction === 'descending' ? -1 : 1;
  return rows.sort((a, b) => compareValues(a[key], b[key]) * sign);
}

export function GroupTable({ group, model, project, onSelect }: {
  group: WorkspaceGroup;
  model: WorkspaceModel;
  project: string;
  onSelect: (item: WorkspaceItem) => void;
}) {
  const [query, setQuery] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const tableRef = useRef<HTMLDivElement>(null);
  const allProjects = !project;
  const { sort, plugins } = useGroupTablePlugins(allProjects ? `workspace-group-all:${group}` : `workspace-group:${group}`, allProjects);

  const currentGroup = listGroups(model).find(entry => entry.id === group)!;
  const recent = recentStatus(model);
  const needle = query.trim().toLowerCase();
  const tableReorder = useGroupTableReorder(group, currentGroup.items, project, Boolean(needle) || sort.length > 0, tableRef);
  const rows = useMemo(() => sortRows(
    tableReorder.orderedItems.map(item => groupRow(item, model.projects)).filter(row => matchesQuery(row, needle)),
    sort,
  ), [tableReorder.orderedItems, model.projects, needle, sort]);

  const { consumeDragged } = tableReorder;
  const open = useCallback((item: WorkspaceItem) => {
    if (consumeDragged()) return;
    setSearchOpen(false);
    onSelect(item);
  }, [consumeDragged, onSelect]);
  const columns = useMemo(
    () => groupColumns(allProjects, open, tableReorder.titleReorder),
    [allProjects, open, tableReorder.titleReorder],
  );

  const failure = groupFailure(group, model, recent);
  const isLoading = model.loading || (group === 'recent' && recent.loading);
  const scope = project ? projectDisplayName(project, model.projects) : t('전체 프로젝트');

  return (
    <section className="workspace-group-view" aria-label={currentGroup.label}>
      <HeaderBarPortal>
        <span className="header-title" role="heading" aria-level={1}>{`${scope} · ${currentGroup.label}`}</span>
      </HeaderBarPortal>
      <GroupTableBar
        count={rows.length}
        query={query}
        onQueryChange={setQuery}
        searchOpen={searchOpen}
        onSearchOpenChange={setSearchOpen}
      />
      {failure.active && (
        <Callout kind="warning">{t('일부 자료 미확인')}{failure.detail ? ` · ${failure.detail}` : ''}</Callout>
      )}
      <div
        ref={tableRef}
        className="workspace-group-table"
        data-reordering={tableReorder.reordering ? 'true' : undefined}
        onPointerDownCapture={tableReorder.onPointerDownCapture}
        onKeyDownCapture={tableReorder.onKeyDownCapture}
      >
        <Card>
          <Table<GroupRow>
            aria-label={currentGroup.label}
            data={rows}
            idKey="id"
            columns={columns}
            plugins={plugins}
            density="compact"
            hasHover
            textOverflow="truncate"
            emptyState={groupEmptyState({
              group,
              model,
              recent,
              hasItems: currentGroup.items.length > 0,
              needle,
              onClear: () => setQuery(''),
            })}
          />
        </Card>
      </div>
      {rows.length > 0 && isLoading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
      {rows.length > 0 && group === 'recent' && recent.unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    </section>
  );
}
