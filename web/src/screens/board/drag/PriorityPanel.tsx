import { useId, useLayoutEffect, useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import {
  DropIndicator, GridList, GridListItem, Menu as AriaMenu, MenuItem, MenuTrigger, Text, useDragAndDrop,
} from 'react-aria-components';
import type { Key } from 'react-aria-components';
import { t } from '../../../app/language';
import { IconButton, IconToggle } from '../../../parts/controls';
import { Callout, SurfacePopover, useToasts } from '../../../parts/surfaces';
import type { PanelDetail } from '../../../shell/PanelLayout';
import { goalLabel } from '../model';
import type { BoardGoal, Project } from '../model';
import { usePriorities } from './Priorities';
import type { PriorityGoal, PriorityGroup, PriorityState } from './Priorities';
import {
  focusGoalToggleFallback, moveFocusDestination, removalFocusDestination, usePriorityFocusHandoff,
} from './menu-handoff';
import type { PriorityFocusHandoff } from './menu-handoff';
import {
  priorityDragType, priorityMoveDelta, reorderedPriorityIds, usePriorityDragGate,
} from './priority-input';
import './drag.css';

function usePriorityToasts() {
  try { return useToasts(); } catch { return null; }
}

export function GoalPriority({ goal, name }: { goal: BoardGoal; name: string }) {
  const priorities = usePriorities([], goal.project), state = priorities.groupOf(goal.project), toasts = usePriorityToasts();
  const included = priorities.rankOf(goal.project, goal.id) > 0;
  if (!state.available) return null;
  return <IconToggle size="small" icon="rank" data-priority-toggle={goal.id} data-source={goal.project}
    isSelected={included} isDisabled={state.busy}
    label={`${name} · ${included ? t('우선순위에서 빼기') : t('우선순위에 넣기')}`}
    onChange={() => {
      const active = document.activeElement;
      void priorities.toggle(goal.project, goal.id).then(result => {
        if (result.error) toasts?.show({ title: result.error.message, key: `priority:${goal.project}`, kind: 'error' });
      });
      if (active instanceof HTMLElement && active.dataset.priorityToggle === goal.id) focusGoalToggleFallback(active);
    }} />;
}

export type PriorityPanelProps = {
  readonly projects: readonly Project[];
  readonly scopeProject?: string;
};

export function priorityGoalLabel(
  goal: Pick<PriorityGoal, 'project' | 'id' | 'seq' | 'title'>,
  projects: readonly Project[],
): string {
  const code = goalLabel(goal, projects);
  return goal.title ? `${code} | ${goal.title}` : code;
}

export function priorityPanelDetail(projects: readonly Project[], scopeProject = ''): PanelDetail {
  return {
    id: 'priority',
    title: t('우선순위'),
    children: <PriorityPanel projects={projects} scopeProject={scopeProject} />,
  };
}

export function PriorityPanel({ projects, scopeProject = '' }: PriorityPanelProps) {
  const priorities = usePriorities(projects, scopeProject);
  const rootRef = useRef<HTMLDivElement>(null);
  const handoff = usePriorityFocusHandoff(rootRef, priorities.groups);
  return (
    <div className="priority-panel" ref={rootRef}>
      <p className="priority-description">
        {t('위에서부터 먼저 처리합니다. 비어 있으면 끝나지 않은 후행 사슬이 긴 Task부터 처리합니다.')}
      </p>
      {priorities.groups.length === 0 ? (
        <p className="priority-empty" role="status">
          {t('넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다')}
        </p>
      ) : priorities.groups.map(group => (
        <PriorityProjectSection
          key={group.project.id}
          group={group}
          projects={projects}
          priorities={priorities}
          handoff={handoff}
        />
      ))}
    </div>
  );
}

function useProjectDragAndDrop(
  group: PriorityGroup,
  projects: readonly Project[],
  priorities: PriorityState,
  handoff: PriorityFocusHandoff,
  disabled: boolean,
) {
  const dragType = priorityDragType(group.project.id);
  return useDragAndDrop<PriorityGoal>({
    isDisabled: disabled,
    acceptedDragTypes: [dragType],
    getAllowedDropOperations: () => ['move'],
    getItems: keys => [...keys].map(key => ({ [dragType]: String(key) })),
    renderDragPreview: items => {
      const id = items[0]?.[dragType] ?? '';
      const goal = group.items.find(entry => entry.id === id);
      return <div className="priority-drag-preview">{goal ? priorityGoalLabel(goal, projects) : id}</div>;
    },
    renderDropIndicator: target => <DropIndicator target={target} className="priority-drop-indicator" />,
    onReorder: event => {
      const nextIds = reorderedPriorityIds(
        group.items.map(item => item.id), event.keys, event.target.key, event.target.dropPosition,
      );
      if (!nextIds) return;
      const movedId = [...event.keys][0];
      if (movedId !== undefined) handoff.schedule(moveFocusDestination(group.project.id, String(movedId)));
      void priorities.reorder(group.project.id, nextIds);
    },
  });
}

function handlePriorityKeyDown(
  event: KeyboardEvent<HTMLDivElement>,
  group: PriorityGroup,
  disabled: boolean,
  priorities: PriorityState,
  handoff: PriorityFocusHandoff,
) {
  if (!event.currentTarget.contains(event.target as Node)) return;
  const delta = priorityMoveDelta({
    altKey: event.altKey, ctrlKey: event.ctrlKey, metaKey: event.metaKey,
    shiftKey: event.shiftKey, key: event.key, isComposing: event.nativeEvent.isComposing,
  });
  if (delta === null) return;
  const row = (event.target instanceof Element ? event.target : null)?.closest<HTMLElement>('[data-priority-item]');
  const goalId = row?.dataset.priorityItem;
  if (!goalId) return;
  event.preventDefault();
  event.stopPropagation();
  const index = group.items.findIndex(entry => entry.id === goalId);
  const target = index + delta;
  if (disabled || index < 0 || target < 0 || target >= group.items.length) return;
  handoff.schedule(moveFocusDestination(group.project.id, goalId));
  void priorities.move(group.project.id, goalId, delta);
}

function PriorityProjectSection({ group, projects, priorities, handoff }: {
  readonly group: PriorityGroup;
  readonly projects: readonly Project[];
  readonly priorities: PriorityState;
  readonly handoff: PriorityFocusHandoff;
}) {
  const headId = useId();
  const disabled = group.busy || !group.available;
  const dragGate = usePriorityDragGate(disabled);
  const { dragAndDropHooks } = useProjectDragAndDrop(group, projects, priorities, handoff, disabled);

  return (
    <section
      className="priority-project"
      data-priority-project={group.project.id}
      data-disabled={disabled || undefined}
      aria-busy={group.busy || undefined}
      aria-labelledby={headId}
    >
      <div className="priority-group-head">
        <h3 id={headId} className="priority-group-name" title={group.project.name}>{group.project.name}</h3>
        {!group.available && <span className="priority-group-meta">{t('실행 제어 불가')}</span>}
        {group.busy && <span className="priority-group-meta" role="status">{t('저장 중…')}</span>}
      </div>
      {group.items.length > 0 ? (
        <div
          className="priority-list-wrap"
          onPointerDownCapture={dragGate.onPointerDownCapture}
          onPointerUpCapture={dragGate.onPointerEndCapture}
          onPointerCancelCapture={dragGate.onPointerEndCapture}
          onDragStartCapture={dragGate.onDragStartCapture}
          onDragEndCapture={dragGate.onPointerEndCapture}
          onKeyDownCapture={event => handlePriorityKeyDown(event, group, disabled, priorities, handoff)}
        >
          <GridList
            aria-label={t('{0} 우선순위', group.project.name)}
            className="priority-list"
            items={group.items}
            dragAndDropHooks={dragAndDropHooks}
          >
            {item => (
              <PriorityRow
                item={item}
                index={group.items.findIndex(entry => entry.id === item.id)}
                items={group.items}
                project={group.project.id}
                projects={projects}
                disabled={disabled}
                priorities={priorities}
                handoff={handoff}
              />
            )}
          </GridList>
        </div>
      ) : (
        <p className="priority-empty">
          {t('넣은 Goal이 없습니다 · Goal별 보기의 Goal 머리에서 넣습니다')}
        </p>
      )}
      {group.error && <Callout kind="error">{group.error}</Callout>}
    </section>
  );
}

function PriorityRow({ item, index, items, project, projects, disabled, priorities, handoff }: {
  readonly item: PriorityGoal;
  readonly index: number;
  readonly items: readonly PriorityGoal[];
  readonly project: string;
  readonly projects: readonly Project[];
  readonly disabled: boolean;
  readonly priorities: PriorityState;
  readonly handoff: PriorityFocusHandoff;
}) {
  const label = priorityGoalLabel(item, projects);
  const onRemove = () => {
    if (disabled) return;
    handoff.schedule(removalFocusDestination(project, items, item.id));
    void priorities.remove(project, item.id);
  };
  return (
    <GridListItem
      id={item.id}
      textValue={label}
      aria-label={`${label} · ${t('우선 {0} · Alt+↑/↓로 순서 이동', index + 1)}`}
      className="priority-row"
      data-priority-item={item.id}
      data-disabled={disabled || undefined}
      aria-disabled={disabled || undefined}
    >
      <span className="priority-rank">{index + 1}</span>
      <IconButton
        slot="drag"
        icon="grip"
        size="small"
        label={t('순서 이동')}
        isDisabled={disabled}
        className="priority-handle"
        style={{ pointerEvents: 'auto' }}
        data-priority-handle=""
      />
      <span className="priority-label" title={label}>{label}</span>
      <div className="priority-row-actions">
        <PriorityRowMenu
          item={item}
          label={label}
          index={index}
          items={items}
          project={project}
          disabled={disabled}
          priorities={priorities}
          handoff={handoff}
        />
        <IconButton
          icon="x"
          size="small"
          label={`${label} · ${t('우선순위에서 빼기')}`}
          isDisabled={disabled}
          onPress={onRemove}
        />
      </div>
    </GridListItem>
  );
}

function PriorityRowMenu({ item, label, index, items, project, disabled, priorities, handoff }: {
  readonly item: PriorityGoal;
  readonly label: string;
  readonly index: number;
  readonly items: readonly PriorityGoal[];
  readonly project: string;
  readonly disabled: boolean;
  readonly priorities: PriorityState;
  readonly handoff: PriorityFocusHandoff;
}) {
  const [open, setOpen] = useState(false);
  if (disabled && open) setOpen(false);
  const menuKey = JSON.stringify([project, item.id]);
  const isOpen = open && !disabled;

  useLayoutEffect(() => {
    if (!isOpen) return;
    handoff.menuOpened(menuKey);
    return () => handoff.menuClosed(menuKey, undefined, true);
  }, [isOpen, handoff, menuKey]);

  const onOpenChange = (next: boolean) => {
    setOpen(next && !disabled);
    if (next && !disabled) handoff.menuOpened(menuKey);
    else handoff.menuClosed(menuKey, { project, id: item.id });
  };

  const options = [
    { id: 'up', label: t('위로'), isDisabled: disabled || index <= 0 },
    { id: 'down', label: t('아래로'), isDisabled: disabled || index >= items.length - 1 },
    { id: 'remove', label: t('우선순위에서 빼기'), isDisabled: disabled },
  ] as const;

  const onAction = (key: Key) => {
    if (disabled) return;
    if (key === 'up' || key === 'down') {
      const delta = key === 'up' ? -1 : 1;
      if (index + delta < 0 || index + delta >= items.length) return;
      handoff.afterMenuClose(menuKey, moveFocusDestination(project, item.id));
      void priorities.move(project, item.id, delta);
      return;
    }
    if (key === 'remove') {
      handoff.afterMenuClose(menuKey, removalFocusDestination(project, items, item.id));
      void priorities.remove(project, item.id);
    }
  };

  return (
    <MenuTrigger isOpen={isOpen} onOpenChange={onOpenChange}>
      <IconButton
        icon="more"
        size="small"
        label={`${label} · ${t('행 동작 더 보기')}`}
        isDisabled={disabled}
        data-priority-menu=""
      />
      <SurfacePopover>
        <AriaMenu
          aria-label={`${label} · ${t('행 동작 더 보기')}`}
          aria-labelledby=""
          className="surface-menu"
          items={options}
          disabledKeys={options.filter(option => option.isDisabled).map(option => option.id)}
          onAction={onAction}
        >
          {option => (
            <MenuItem id={option.id} textValue={option.label} className="surface-item">
              <Text slot="label" className="surface-label">{option.label}</Text>
            </MenuItem>
          )}
        </AriaMenu>
      </SurfacePopover>
    </MenuTrigger>
  );
}
