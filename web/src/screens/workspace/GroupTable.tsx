import { useEffect, useMemo, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent, RefObject } from 'react';
import { Dialog, DialogTrigger } from 'react-aria-components';
import type { Key } from 'react-aria-components';
import type { WorkspaceGroup } from '../../app/address';
import { t } from '../../app/language';
import { useHeaderWidth } from '../../header/fit';
import { PortalSlot, PreservedFocus, SlotHost } from '../../header/slots';
import { Button, Icon, IconButton, TextInput } from '../../parts/controls';
import { Callout, SurfacePopover } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn, TableRow } from '../../parts/table';
import { useMedia } from '../../shell/environment';
import { LayoutFocus, layoutTarget } from '../../shell/LayoutFocus';
import type { LayoutFocusSnapshot } from '../../shell/LayoutFocus';
import type { ProjectPrefix } from '../board/model';
import { ChatStatus, ItemStatus, goalItemId, itemGoalNumber, itemMeta, itemTitle, listGroups, recentUnconfirmed } from './GoalList';
import { useWorkspaceReorder } from './reorder';
import type { DragState, ReorderRowSpec } from './reorder';
import { goalOrderFor, useWorkspaceOrder } from './summary';
import type { WorkspaceOrderSnapshot } from './summary';
import type { WorkspaceItem, WorkspaceModel } from './types';
import { mergeOrder, orderByKeys } from './viewOrder';

const GROUP_SEARCH_FOLD_WIDTH = 560;

function projectName(id: string, projects: readonly ProjectPrefix[]) {
  const found = projects.find(project => project.id === id);
  return found?.name || id;
}

function matchesQuery(item: WorkspaceItem, projects: readonly ProjectPrefix[], needle: string) {
  if (!needle) return true;
  const number = itemGoalNumber(item, projects).toLowerCase();
  const rawId = item.target.kind === 'goal' ? item.target.goal.toLowerCase() : '';
  const title = itemTitle(item).toLowerCase();
  return number.includes(needle) || rawId.includes(needle) || title.includes(needle);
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

function hasActiveTableSort(root: HTMLElement | null): boolean {
  return Boolean(root?.querySelector('th[aria-sort="ascending"], th[aria-sort="descending"]'));
}

function useTableSorted(ref: RefObject<HTMLDivElement | null>): boolean {
  const [sorted, setSorted] = useState(false);
  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    const sync = () => setSorted(hasActiveTableSort(node));
    sync();
    const observer = new MutationObserver(sync);
    observer.observe(node, { subtree: true, attributes: true, attributeFilter: ['aria-sort'] });
    return () => observer.disconnect();
  }, [ref]);
  return sorted;
}

type TitleCellReorder = {
  readonly enabled: boolean;
  readonly touchLayout: boolean;
  readonly drag: DragState | null;
};

function titleCellDragAttrs(item: WorkspaceItem, reorder?: TitleCellReorder) {
  if (!reorder) return { groupId: undefined, itemKey: undefined, dragging: undefined, dropPosition: undefined };
  const groupId = `goals:${item.target.project}`;
  const itemKey = goalItemId(item);
  const sameGroup = reorder.drag?.groupId === groupId;
  return {
    groupId,
    itemKey,
    dragging: sameGroup && reorder.drag?.fromKey === itemKey ? true : undefined,
    dropPosition: sameGroup && reorder.drag?.overKey === itemKey ? (reorder.drag?.position ?? undefined) : undefined,
  };
}

function GroupTitleCell({ item, reorder }: { item: WorkspaceItem; reorder?: TitleCellReorder }) {
  const attrs = titleCellDragAttrs(item, reorder);
  return (
    <span
      className="workspace-group-cell-title"
      data-reorder-box={attrs.groupId}
      data-reorder-item={attrs.itemKey}
      data-dragging={attrs.dragging}
      data-drop-position={attrs.dropPosition}
    >
      {reorder?.touchLayout && (
        <button
          type="button"
          className="workspace-reorder-handle"
          data-reorder-handle=""
          aria-label={t('순서 이동')}
          title={t('순서 이동')}
          disabled={!reorder.enabled}
          onPointerDown={event => event.stopPropagation()}
          onClick={event => event.stopPropagation()}
        >
          <Icon name="grip" />
        </button>
      )}
      {item.target.kind === 'goal' && <ItemStatus item={item} />}
      <span className="workspace-choice-title" data-user>{itemTitle(item)}</span>
      {item.target.kind === 'chat' && item.chat && <ChatStatus chat={item.chat} />}
    </span>
  );
}

function buildColumns(
  allProjects: boolean,
  projects: readonly ProjectPrefix[],
  titleReorder?: TitleCellReorder,
): readonly TableColumn<WorkspaceItem>[] {
  return [
    ...(allProjects ? [{
      id: 'project',
      label: t('프로젝트'),
      minWidth: 100,
      width: 140,
      kind: 'meta' as const,
      sortValue: (item: WorkspaceItem) => projectName(item.target.project, projects),
      render: (item: WorkspaceItem) => projectName(item.target.project, projects),
    }] : []),
    {
      id: 'id',
      label: 'ID',
      minWidth: 88,
      width: 110,
      kind: 'id',
      sortValue: item => item.seq ?? 0,
      render: item => itemGoalNumber(item, projects),
    },
    {
      id: 'title',
      label: t('제목'),
      minWidth: 180,
      kind: 'title',
      rowHeader: true,
      sortValue: item => itemTitle(item),
      render: item => <GroupTitleCell item={item} reorder={titleReorder} />,
    },
    {
      id: 'status',
      label: t('상태'),
      minWidth: 96,
      width: 120,
      kind: 'meta',
      sortValue: item => itemMeta(item),
      render: item => itemMeta(item),
    },
  ];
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
  headRef: RefObject<HTMLElement | null>,
  searchSlot: HTMLElement,
  onSearchOpenChange: (open: boolean) => void,
) {
  const phone = useMedia('(width < 760px)');
  const prevFolded = useRef(phone || window.innerWidth < GROUP_SEARCH_FOLD_WIDTH);
  const headWidth = useHeaderWidth(headRef, next => {
    const nextFolded = window.matchMedia('(width < 760px)').matches || next < GROUP_SEARCH_FOLD_WIDTH;
    const wasFolded = prevFolded.current;
    prevFolded.current = nextFolded;
    if (!nextFolded && wasFolded) onSearchOpenChange(false);
    if (nextFolded && !wasFolded && searchSlot.contains(document.activeElement)) onSearchOpenChange(true);
  });
  const folded = phone || headWidth < GROUP_SEARCH_FOLD_WIDTH;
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

function groupHeadFocus(saved: LayoutFocusSnapshot, root: HTMLDivElement) {
  if (!saved.key.startsWith('group-search')) return null;
  return root.querySelector<HTMLInputElement>('.workspace-group-search input')
    ?? layoutTarget(root, 'group-search');
}

function GroupTableHead({ label, count, query, onQueryChange, searchOpen, onSearchOpenChange }: {
  label: string;
  count: number;
  query: string;
  onQueryChange: (value: string) => void;
  searchOpen: boolean;
  onSearchOpenChange: (open: boolean) => void;
}) {
  const headRef = useRef<HTMLElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const [searchSlot] = useState(() => document.createElement('div'));
  const folded = useGroupSearchFold(headRef, searchSlot, onSearchOpenChange);
  const pendingRestore = useRef<(() => void) | null>(null);
  useEffect(() => {
    const restore = pendingRestore.current;
    pendingRestore.current = null;
    restore?.();
  });
  return (
    <LayoutFocus mode={`${folded}`} resolve={groupHeadFocus}>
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
              type="search"
              label={t('번호·제목 찾기')}
              placeholder={t('번호·제목 찾기')}
              size="small"
              value={query}
              inputRef={searchRef}
              onChange={onQueryChange}
            />
          </div>
        </PortalSlot>
        <header className="workspace-group-head" ref={headRef}>
          <h1>
            <span className="workspace-group-title" title={label}>{label}</span>
            <span className="workspace-meta">{count}</span>
          </h1>
          <GroupSearch
            slot={searchSlot}
            inputRef={searchRef}
            folded={folded}
            filtered={Boolean(query.trim())}
            isOpen={searchOpen}
            onOpenChange={onSearchOpenChange}
          />
        </header>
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
  if (ignoreHeader && element.closest('thead, .table-resize, .table-group')) return undefined;
  const row = element.closest<HTMLElement>('tbody tr[data-key]');
  return row?.dataset.key ? specs.get(row.dataset.key) : undefined;
}

function useGroupTableReorder(
  group: WorkspaceGroup,
  items: readonly WorkspaceItem[],
  project: string,
  needle: string,
  tableRef: RefObject<HTMLDivElement | null>,
) {
  const touchLayout = useMedia('(hover: none), (pointer: coarse)');
  const reorder = useWorkspaceReorder(tableRef, touchLayout);
  const { order, setGoalOrder } = useWorkspaceOrder();
  const isSorted = useTableSorted(tableRef);
  const activeGroup = group === 'active';
  const orderedItems = useMemo(
    () => (activeGroup ? orderActiveGroupItems(items, project, order) : items),
    [activeGroup, items, project, order],
  );
  const canReorder = activeGroup && !needle && !isSorted;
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

export function GroupTable({ group, model, project, onSelect }: {
  group: WorkspaceGroup;
  model: WorkspaceModel;
  project: string;
  onSelect: (item: WorkspaceItem) => void;
}) {
  const [query, setQuery] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const tableRef = useRef<HTMLDivElement>(null);

  const currentGroup = listGroups(model).find(entry => entry.id === group)!;
  const recent = recentStatus(model);
  const needle = query.trim().toLowerCase();
  const tableReorder = useGroupTableReorder(group, currentGroup.items, project, needle, tableRef);
  const filtered = useMemo(
    () => tableReorder.orderedItems.filter(item => matchesQuery(item, model.projects, needle)),
    [tableReorder.orderedItems, model.projects, needle],
  );
  const allProjects = !project;
  const columns = useMemo(
    () => buildColumns(allProjects, model.projects, tableReorder.titleReorder),
    [allProjects, model.projects, tableReorder.titleReorder],
  );

  const rows = useMemo<TableRow<WorkspaceItem>[]>(() => filtered.map(item => ({
    id: encodeURIComponent(item.key),
    value: item,
    textValue: [
      allProjects ? projectName(item.target.project, model.projects) : '',
      itemGoalNumber(item, model.projects),
      itemTitle(item),
      itemMeta(item),
    ].filter(Boolean).join(' '),
  })), [filtered, allProjects, model.projects]);

  const activate = (key: Key) => {
    if (tableReorder.consumeDragged()) return;
    const row = rows.find(entry => entry.id === key);
    if (!row) return;
    setSearchOpen(false);
    onSelect(row.value);
  };

  const failure = groupFailure(group, model, recent);
  const isLoading = model.loading || (group === 'recent' && recent.loading);

  return (
    <section className="workspace-group-view" aria-label={currentGroup.label}>
      <GroupTableHead
        label={currentGroup.label}
        count={currentGroup.items.length}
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
        <DataTable
          widthKey={allProjects ? `workspace-group-all:${group}` : `workspace-group:${group}`}
          room="title"
          saved={allProjects ? ['project', 'id', 'status'] : ['id', 'status']}
          label={currentGroup.label}
          columns={columns}
          items={rows}
          onRowAction={activate}
          emptyState={groupEmptyState({
            group,
            model,
            recent,
            hasItems: currentGroup.items.length > 0,
            needle,
            onClear: () => setQuery(''),
          })}
        />
      </div>
      {rows.length > 0 && isLoading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
      {rows.length > 0 && group === 'recent' && recent.unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    </section>
  );
}
