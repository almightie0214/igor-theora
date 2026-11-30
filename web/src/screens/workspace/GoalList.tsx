import { Component, createRef, useContext, useMemo, useRef } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, ReactNode } from 'react';
import { Badge } from '@astryxdesign/core/Badge';
import { Button } from '@astryxdesign/core/Button';
import { Code } from '@astryxdesign/core/Code';
import { SideNavItem, SideNavSection } from '@astryxdesign/core/SideNav';
import { HStack } from '@astryxdesign/core/Stack';
import { StatusDot } from '@astryxdesign/core/StatusDot';
import type { StatusDotVariant } from '@astryxdesign/core/StatusDot';
import { Text } from '@astryxdesign/core/Text';
import type { Address, WorkspaceGroup } from '../../app/address';
import { t } from '../../app/language';
import { CurrentProjectContext, isCurrentTabClick, useNavigate } from '../../app/navigation';
import { ConsoleDataContext } from '../../data';
import { useProjectPrefix } from '../../header/HeaderServices';
import { CountBadge, Icon, StatusIndicator } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useMedia } from '../../shell/environment';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { noticeKind } from '../inbox/model';
import type { Notice } from '../inbox/model';
import { groupHref, href as workspaceHref, rememberTarget, routedTarget } from './navigation';
import { isProjectExpanded, projectDisplayName, readableProjects } from './projectExpand';
import type { ProjectExpandedMap } from './projectExpand';
import { lookupReorderSpec, reorderSpecKey, useWorkspaceReorder } from './reorder';
import type { ReorderRowSpec } from './reorder';
import {
  goalOrderFor, useOptionalWorkspaceSummaryStore, useWorkspaceList,
  useWorkspaceOrder, useWorkspaceProjectExpanded,
} from './summary';
import type { WorkspaceOrderSnapshot } from './summary';
import { readConfirmed, targetKey } from './types';
import type { ChatSummary, WorkspaceItem, WorkspaceModel } from './types';
import { orderByKeys } from './viewOrder';
import './workspace.css';

export const GROUP_LIMIT = 5;

export type ListGroup = { id: WorkspaceGroup; label: string; items: readonly WorkspaceItem[] };

export function listGroups(model: WorkspaceModel): readonly ListGroup[] {
  return [
    { id: 'attention', label: t('답이 필요함'), items: model.attention },
    { id: 'active', label: t('진행 중'), items: model.active },
    { id: 'designing', label: t('설계 중'), items: model.designing },
    { id: 'recent', label: t('최근 끝남'), items: model.recent },
    { id: 'unresolved', label: t('미확인'), items: model.unresolved },
  ];
}
/** Default selection and rendering consume exactly this order and bounded membership.
 * Unobserved ended identities belong to history, not an unbounded extra group. */
export function displayedItems(model: WorkspaceModel) {
  return listGroups(model).flatMap(group => group.items.slice(0, GROUP_LIMIT));
}
function unknownActivity(item: WorkspaceItem, model: WorkspaceModel) {
  if (item.target.kind !== 'goal') return false;
  const target = item.target;
  const history = model.coverage.find(source => source.project === target.project)?.finished?.history.data;
  const listed = history?.groups.some(group => group.project === target.project && group.goal === target.goal);
  // Outside a successful bounded page is older coverage, not a missing timestamp.
  return listed || model.history.ranges.find(range => range.project === target.project)?.hasMore !== true;
}
export function recentUnconfirmed(model: WorkspaceModel) {
  return model.coverage.some(({ snapshot, finished }) => snapshot && finished && (!readConfirmed(finished.heads) || !readConfirmed(finished.history)))
    || model.unknownRecent.some(item => unknownActivity(item, model));
}
export function hasUnreadFinishedGoals(model: WorkspaceModel) {
  return model.coverage.some(({ snapshot, finished, finishedGoals }) => snapshot && !finished && (finishedGoals ?? 0) > 0);
}
export function ItemStatus({ item }: { item: WorkspaceItem }) {
  return item.status ? <StatusIndicator status={item.status as Status} /> : <span>{t('미확인')}</span>;
}
export function itemMeta(item: WorkspaceItem) {
  if (item.reasons.includes('design_stalled')) return t('검토 멈춤');
  if (item.reasons.includes('failure_choice')) return t('실패 처리');
  if (item.reasons.includes('design_ready')) return t('등록 대기');
  if (item.reasons.includes('design_ask')) return item.notices.some(n => n.ask === 'revise') ? t('초안 수정') : t('초안 작성');
  if (item.reasons.includes('human_question') || item.reasons.includes('choice')) return t('질문');
  if (item.notices.length > 0) return noticeKind(item.notices[0] as Notice);
  if (item.progress) return `${item.progress.done}/${item.progress.total}`;
  if (item.chat?.has_draft) return t('초안');
  return '';
}
export function ChatStatus({ chat }: { chat: ChatSummary }) {
  const failed = Boolean(chat.error) && !chat.running;
  const answering = !failed && (Boolean(chat.running) || (Boolean(chat.pending) && !(chat.pending_choice && chat.pending_choice > 0)));
  const unread = (chat.unread_answers ?? 0) + (chat.unread_errors ?? 0);
  if (!failed && !answering && unread <= 0) return null;
  return <span className="workspace-chat-status">
    {failed ? <span className="workspace-chat-error" title={chat.error}><Icon name="triangle" label={t('오류')} /></span>
      : answering && <span className="workspace-chat-running"><Icon name="spinner" className="control-spin" label={t('답하는 중')} /></span>}
    {unread > 0 && <CountBadge count={unread} label={t('읽지 않은 답 {0}개', unread)} />}
  </span>;
}

type DotSpec =
  | { kind: 'dot'; variant: StatusDotVariant; label: string; isPulsing?: boolean }
  | { kind: 'unknown'; label: string };

const goalStatusDots: Record<string, { variant: StatusDotVariant; label: () => string; isPulsing?: boolean }> = {
  running: { variant: 'accent', label: () => t('실행 중'), isPulsing: true },
  blocked: { variant: 'error', label: () => t('막힘') },
  done: { variant: 'success', label: () => t('완료') },
  warn: { variant: 'warning', label: () => t('경고') },
  paused: { variant: 'neutral', label: () => t('일시정지') },
  closed: { variant: 'neutral', label: () => t('닫힘') },
  open: { variant: 'neutral', label: () => t('열림') },
  pending: { variant: 'neutral', label: () => t('대기') },
  ready: { variant: 'neutral', label: () => t('대기') },
};

function hasBlockedReason(reasons: readonly string[]) {
  return reasons.includes('blocked') || reasons.includes('failure_choice');
}
function chatDotSpec(item: WorkspaceItem): DotSpec {
  const chat = item.chat;
  if (chat) {
    if (Boolean(chat.error) && !chat.running) return { kind: 'dot', variant: 'error', label: t('오류') };
    const answering = Boolean(chat.running) || (Boolean(chat.pending) && !(chat.pending_choice && chat.pending_choice > 0));
    if (answering) return { kind: 'dot', variant: 'accent', label: t('답하는 중'), isPulsing: true };
  }
  if (item.reasons.length > 0) return { kind: 'dot', variant: 'warning', label: t('답 대기') };
  return chat ? { kind: 'dot', variant: 'neutral', label: t('대기') } : { kind: 'unknown', label: t('미확인') };
}
function goalDotSpec(item: WorkspaceItem): DotSpec {
  if (item.status === 'blocked' || hasBlockedReason(item.reasons)) return { kind: 'dot', variant: 'error', label: t('막힘') };
  if (item.reasons.length > 0) return { kind: 'dot', variant: 'warning', label: t('답 대기') };
  if (!item.status) return { kind: 'unknown', label: t('미확인') };
  const mapped = goalStatusDots[item.status];
  return mapped
    ? { kind: 'dot', variant: mapped.variant, label: mapped.label(), isPulsing: mapped.isPulsing }
    : { kind: 'dot', variant: 'neutral', label: item.status };
}
function itemDotSpec(item: WorkspaceItem): DotSpec {
  if (item.target.kind === 'chat') return chatDotSpec(item);
  if (item.target.kind === 'notice') {
    return hasBlockedReason(item.reasons)
      ? { kind: 'dot', variant: 'error', label: t('막힘') }
      : { kind: 'dot', variant: 'warning', label: t('답 대기') };
  }
  return goalDotSpec(item);
}
export function ItemDot({ item }: { item: WorkspaceItem }) {
  const spec = itemDotSpec(item);
  if (spec.kind === 'unknown') return <span className="workspace-unknown-dot" role="img" aria-label={spec.label} />;
  return <StatusDot variant={spec.variant} label={spec.label} isPulsing={spec.isPulsing} />;
}

export function itemGoalNumber(item: WorkspaceItem, projects: readonly ProjectPrefix[]) {
  if (!item.seq) return '';
  const id = item.target.kind === 'goal' ? item.target.goal : item.chat?.goal ?? '';
  return goalLabel({ project: item.target.project, id, seq: item.seq }, projects);
}
export function itemTitle(item: WorkspaceItem) {
  return item.title || (item.target.kind === 'chat' ? t('새 대화') : item.target.project);
}
function ConnectedProjectPrefixText({ projectId, projects }: { projectId: string; projects: readonly ProjectPrefix[] }) {
  const prefix = useProjectPrefix(projectId);
  return <>{prefix || projects.find(entry => entry.id === projectId)?.prefix || 'G'}</>;
}
export function ProjectPrefixText({ projectId, projects }: { projectId: string; projects: readonly ProjectPrefix[] }) {
  if (useContext(ConsoleDataContext)) return <ConnectedProjectPrefixText projectId={projectId} projects={projects} />;
  return <>{projects.find(entry => entry.id === projectId)?.prefix || 'G'}</>;
}
type WorkspaceReorder = ReturnType<typeof useWorkspaceReorder>;

export function goalItemId(item: WorkspaceItem): string {
  return item.target.kind === 'goal' ? item.target.goal : item.key;
}
function ReorderHandle({ groupId, itemKey }: { groupId: string; itemKey: string }) {
  return (
    <button type="button" className="workspace-reorder-handle" data-reorder-handle=""
      data-reorder-handle-box={groupId} data-reorder-handle-item={itemKey}
      aria-label={t('순서 이동')} title={t('순서 이동')}>
      <Icon name="grip" />
    </button>
  );
}
function reorderAttrs(reorder?: WorkspaceReorder, spec?: ReorderRowSpec) {
  if (!reorder || !spec) return {};
  const active = reorder.drag?.groupId === spec.groupId;
  return {
    draggable: false as const,
    'data-reorder-box': spec.groupId,
    'data-reorder-item': spec.itemKey,
    'data-dragging': active && reorder.drag?.fromKey === spec.itemKey ? true : undefined,
    'data-drop-position': active && reorder.drag?.overKey === spec.itemKey ? (reorder.drag?.position ?? undefined) : undefined,
  };
}
function sectionCount(value: number) {
  return <Text size="sm" color="secondary" hasTabularNumbers>{value}</Text>;
}
function chatUnreadCount(item: WorkspaceItem) {
  if (item.target.kind !== 'chat' || !item.chat) return 0;
  return (item.chat.unread_answers ?? 0) + (item.chat.unread_errors ?? 0);
}
function itemAriaLabel(item: WorkspaceItem, projects: readonly ProjectPrefix[], meta: string, unread: number) {
  const head = [itemGoalNumber(item, projects), itemTitle(item)].filter(Boolean).join(' ');
  const unreadLabel = unread > 0 ? t('읽지 않은 답 {0}개', unread) : '';
  return [head, itemDotSpec(item).label, meta, unreadLabel].filter(Boolean).join(' · ');
}
function itemEndContent(item: WorkspaceItem, projects: readonly ProjectPrefix[], meta: string, unread: number, showProjectChip: boolean) {
  if (!meta && unread <= 0 && !showProjectChip) return undefined;
  return (
    <HStack gap={1} align="center">
      {unread > 0 && <Badge variant="info" label={String(unread)} role="img" aria-label={t('읽지 않은 답 {0}개', unread)} />}
      {meta && <Text size="sm" color="secondary">{meta}</Text>}
      {showProjectChip && (
        <Code data-project-chip={item.target.project}><ProjectPrefixText projectId={item.target.project} projects={projects} /></Code>
      )}
    </HStack>
  );
}
function GoalRow({ item, listProject, projects, current, select, showProjectChip = false, reorder, reorderSpec }: {
  item: WorkspaceItem; listProject: string; projects: readonly ProjectPrefix[]; current: string;
  select: (item: WorkspaceItem) => void; showProjectChip?: boolean;
  reorder?: WorkspaceReorder; reorderSpec?: ReorderRowSpec;
}) {
  const meta = itemMeta(item), unread = chatUnreadCount(item);
  const showHandle = Boolean(reorder && reorderSpec && reorder.touchLayout);
  return (
    <SideNavItem
      size="sm"
      href={workspaceHref(item.target, listProject)}
      label={itemTitle(item)}
      aria-label={itemAriaLabel(item, projects, meta, unread)}
      isSelected={item.key === current}
      icon={<ItemDot item={item} />}
      endContent={itemEndContent(item, projects, meta, unread, showProjectChip)}
      actions={showHandle ? <ReorderHandle groupId={reorderSpec!.groupId} itemKey={reorderSpec!.itemKey} /> : undefined}
      onClick={event => {
        if (!isCurrentTabClick(event)) return;
        event.preventDefault();
        if (reorder?.consumeDragged()) return;
        select(item);
      }}
      data-item-key={item.key}
      {...reorderAttrs(reorder, reorderSpec)}
    />
  );
}
type FollowLink = (to: string) => (event: ReactMouseEvent) => void;
function GroupSection({ group, project, projects, current, select, follow, showProjectChip = false, reorder, order, specs }: {
  group: ListGroup; project: string; projects: readonly ProjectPrefix[]; current: string;
  select: (item: WorkspaceItem) => void; follow: FollowLink; showProjectChip?: boolean;
  reorder?: WorkspaceReorder; order?: WorkspaceOrderSnapshot; specs?: ReadonlyMap<string, ReorderRowSpec>;
}) {
  if (!group.items.length) return null;
  const reorderActive = Boolean(group.id === 'active' && project && reorder && order && specs);
  const ordered = reorderActive ? orderByKeys(group.items, goalItemId, goalOrderFor(order!, project)) : group.items;
  const visible = ordered.slice(0, GROUP_LIMIT), remaining = ordered.length - visible.length;
  const moreHref = groupHref(group.id, project);
  return (
    <SideNavSection title={group.label} endContent={sectionCount(ordered.length)}>
      {visible.map(item => {
        const spec = reorderActive ? specs!.get(reorderSpecKey(`goals:${project}`, goalItemId(item))) : undefined;
        return <GoalRow key={item.key} item={item} listProject={project} projects={projects} current={current}
          select={select} showProjectChip={showProjectChip} reorder={spec ? reorder : undefined} reorderSpec={spec} />;
      })}
      {remaining > 0 && <SideNavItem size="sm" href={moreHref} label={t('{0}개 더 보기', remaining)} onClick={follow(moreHref)} />}
    </SideNavSection>
  );
}
function projectGroupStats(entry: WorkspaceModel['coverage'][number], model: WorkspaceModel) {
  const projectId = entry.project;
  const active = model.active.filter(item => item.target.project === projectId);
  const designing = model.designing.filter(item => item.target.project === projectId);
  const recent = model.recent.filter(item => item.target.project === projectId);
  const designReady = Boolean(entry.chats && readConfirmed(model.chats));
  const recentReady = Boolean(entry.finished && readConfirmed(entry.finished.heads) && readConfirmed(entry.finished.history));
  return {
    name: projectDisplayName(projectId, model.projects), active, quiet: !active.length && !designing.length,
    designCount: designing.length > 0 || designReady ? designing.length : undefined,
    recentCount: recent.length > 0 || recentReady ? recent.length : undefined,
  };
}
function ProjectGroupRow({ entry, model, current, select, follow, expanded, onToggle, reorder, order, specs }: {
  entry: WorkspaceModel['coverage'][number]; model: WorkspaceModel; current: string;
  select: (item: WorkspaceItem) => void; follow: FollowLink;
  expanded: boolean; onToggle: (projectId: string, next: boolean) => void;
  reorder: WorkspaceReorder; order: WorkspaceOrderSnapshot; specs: ReadonlyMap<string, ReorderRowSpec>;
}) {
  const projectId = entry.project;
  const { name, active, quiet, designCount, recentCount } = projectGroupStats(entry, model);
  const projectSpec = specs.get(reorderSpecKey('projects', projectId));
  const orderedActive = orderByKeys(active, goalItemId, goalOrderFor(order, projectId));
  const visibleActive = orderedActive.slice(0, GROUP_LIMIT), remainingActive = orderedActive.length - visibleActive.length;
  const activeMoreHref = groupHref('active', projectId);
  const designHref = groupHref('designing', projectId);
  const recentHref = groupHref('recent', projectId);
  return (
    <div data-project-row={projectId}>
      <SideNavItem
        size="md"
        icon={<Icon name="folder" />}
        label={name}
        endContent={<Text size="sm" color="secondary" hasTabularNumbers>{quiet ? t('조용함') : t('진행 {0}', active.length)}</Text>}
        actions={reorder.touchLayout && projectSpec ? <ReorderHandle groupId="projects" itemKey={projectId} /> : undefined}
        collapsible={{
          isCollapsed: !expanded,
          onCollapsedChange: nextCollapsed => { if (!reorder.consumeDragged()) onToggle(projectId, !nextCollapsed); },
        }}
        {...reorderAttrs(reorder, projectSpec)}
      >
        {expanded ? <>
          {visibleActive.map(item => (
            <GoalRow key={item.key} item={item} listProject="" projects={model.projects} current={current}
              select={select} reorder={reorder} reorderSpec={specs.get(reorderSpecKey(`goals:${projectId}`, goalItemId(item)))} />
          ))}
          {remainingActive > 0 && <SideNavItem size="sm" href={activeMoreHref} label={t('{0}개 더 보기', remainingActive)} onClick={follow(activeMoreHref)} />}
          <SideNavItem size="sm" href={designHref} label={t('설계 중')}
            endContent={designCount !== undefined ? sectionCount(designCount) : undefined} onClick={follow(designHref)} />
          <SideNavItem size="sm" href={recentHref} label={t('최근 끝남')}
            endContent={recentCount !== undefined ? sectionCount(recentCount) : undefined} onClick={follow(recentHref)} />
        </> : <></>}
      </SideNavItem>
    </div>
  );
}
function addActiveGoalSpecs(
  specs: Map<string, ReorderRowSpec>, projectId: string, items: readonly WorkspaceItem[],
  order: WorkspaceOrderSnapshot, setGoalOrder: (projectId: string, next: readonly string[]) => void,
) {
  const ordered = orderByKeys(items, goalItemId, goalOrderFor(order, projectId));
  const allKeys = ordered.map(goalItemId), visible = ordered.slice(0, GROUP_LIMIT), visibleKeys = visible.map(goalItemId);
  const groupId = `goals:${projectId}`;
  for (const item of visible) {
    const itemKey = goalItemId(item);
    specs.set(reorderSpecKey(groupId, itemKey), { groupId, itemKey, visibleKeys, allKeys, onCommit: next => setGoalOrder(projectId, next) });
  }
}
function collectListReorderSpecs(
  model: WorkspaceModel, project: string, expanded: ProjectExpandedMap, order: WorkspaceOrderSnapshot,
  setProjectOrder: (next: readonly string[]) => void, setGoalOrder: (projectId: string, next: readonly string[]) => void,
): ReadonlyMap<string, ReorderRowSpec> {
  const specs = new Map<string, ReorderRowSpec>();
  if (project) {
    addActiveGoalSpecs(specs, project, model.active, order, setGoalOrder);
    return specs;
  }
  const projects = orderByKeys(readableProjects(model), entry => entry.project, order.projects);
  const projectIds = projects.map(entry => entry.project);
  for (const entry of projects) {
    specs.set(reorderSpecKey('projects', entry.project), {
      groupId: 'projects', itemKey: entry.project, visibleKeys: projectIds, allKeys: projectIds, onCommit: setProjectOrder,
    });
    if (isProjectExpanded(entry.project, expanded)) {
      addActiveGoalSpecs(specs, entry.project, model.active.filter(item => item.target.project === entry.project), order, setGoalOrder);
    }
  }
  return specs;
}
function AllProjectsList({ model, current, select, follow, expanded, setExpanded, reorder, order, specs }: {
  model: WorkspaceModel; current: string; select: (item: WorkspaceItem) => void; follow: FollowLink;
  expanded: ProjectExpandedMap; setExpanded: (projectId: string, expanded: boolean) => void;
  reorder: WorkspaceReorder; order: WorkspaceOrderSnapshot; specs: ReadonlyMap<string, ReorderRowSpec>;
}) {
  const projects = orderByKeys(readableProjects(model), entry => entry.project, order.projects);
  return <>
    <GroupSection group={{ id: 'attention', label: t('답이 필요함'), items: model.attention }}
      project="" projects={model.projects} current={current} select={select} follow={follow} showProjectChip />
    {projects.length > 0 && (
      <SideNavSection title={t('프로젝트')} endContent={sectionCount(projects.length)}>
        {projects.map(entry => (
          <ProjectGroupRow key={`project:${entry.project}`} entry={entry} model={model} current={current}
            select={select} follow={follow} expanded={isProjectExpanded(entry.project, expanded)}
            onToggle={setExpanded} reorder={reorder} order={order} specs={specs} />
        ))}
      </SideNavSection>
    )}
    <GroupSection group={{ id: 'unresolved', label: t('미확인'), items: model.unresolved }}
      project="" projects={model.projects} current={current} select={select} follow={follow} />
  </>;
}
class ListFocusBoundary extends Component<{ children: ReactNode }, Record<string, never>> {
  private root = createRef<HTMLDivElement>();
  getSnapshotBeforeUpdate(): string | null {
    const active = document.activeElement;
    if (!(active instanceof HTMLElement) || !this.root.current?.contains(active)) return null;
    return active.dataset.itemKey ?? null;
  }
  componentDidUpdate(_props: { children: ReactNode }, _state: Record<string, never>, key: string | null) {
    if (!key || !this.root.current) return;
    const active = document.activeElement;
    if (active instanceof HTMLElement && active !== document.body && this.root.current.contains(active)) return;
    const next = [...this.root.current.querySelectorAll<HTMLElement>('[data-item-key]')]
      .find(node => node.dataset.itemKey === key);
    next?.focus({ preventScroll: true });
  }
  render() { return <div ref={this.root}>{this.props.children}</div>; }
}
function GoalListHead({ create }: { create?: () => void }) {
  if (!create) return null;
  return (
    <div className="workspace-list-head">
      <Button variant="secondary" size="sm" width="100%" icon={<Icon name="plus" />} label={t('새 Goal 대화')} onClick={create} />
    </div>
  );
}
export function GoalList({ model, project = '', current, select, create, onNavigate }: {
  model: WorkspaceModel; project?: string; current: string; select: (item: WorkspaceItem) => void;
  create?: () => void; onNavigate?: () => void;
}) {
  const navigate = useNavigate();
  const listRef = useRef<HTMLDivElement>(null);
  const touchLayout = useMedia('(hover: none), (pointer: coarse)');
  const reorder = useWorkspaceReorder(listRef, touchLayout);
  const { expanded, setExpanded } = useWorkspaceProjectExpanded();
  const { order, setProjectOrder, setGoalOrder } = useWorkspaceOrder();
  const specs = useMemo(
    () => collectListReorderSpecs(model, project, expanded, order, setProjectOrder, setGoalOrder),
    [model, project, expanded, order, setProjectOrder, setGoalOrder],
  );
  const follow: FollowLink = to => event => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    onNavigate?.();
    navigate(to);
  };
  const onPointerDownCapture = (event: ReactPointerEvent<HTMLDivElement>) => {
    const spec = lookupReorderSpec(event.target, specs);
    if (spec) reorder.beginPointer(event, spec);
  };
  const onKeyDownCapture = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const spec = lookupReorderSpec(event.target, specs);
    if (spec) reorder.handleKeyDown(event, spec);
  };
  const groups = listGroups(model), items = displayedItems(model), unconfirmed = recentUnconfirmed(model);
  const settledEmpty = !items.length && !model.loading && !unconfirmed && !hasUnreadFinishedGoals(model);
  return <>
    <GoalListHead create={create} />
    {model.failed && <Callout kind="warning">{t('일부 자료 미확인')}{model.failureDetail ? ` · ${model.failureDetail}` : ''}</Callout>}
    {settledEmpty && <p className="workspace-empty">{model.failed ? t('불러온 Goal이 없습니다.') : t('Goal이 없습니다.')}</p>}
    <ListFocusBoundary>
      <div ref={listRef} className="workspace-list-body" data-reordering={reorder.drag ? 'true' : undefined}
        onPointerDownCapture={onPointerDownCapture} onKeyDownCapture={onKeyDownCapture}>
        {!project ? (
          <AllProjectsList model={model} current={current} select={select} follow={follow}
            expanded={expanded} setExpanded={setExpanded} reorder={reorder} order={order} specs={specs} />
        ) : groups.map(group => (
          <GroupSection key={group.id} group={group} project={project} projects={model.projects}
            current={current} select={select} follow={follow} reorder={reorder} order={order} specs={specs} />
        ))}
      </div>
    </ListFocusBoundary>
    {model.loading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
    {unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    <SideNavItem size="sm" href={model.history.href} label={t('작업 이력에서 더 보기')} onClick={follow(model.history.href)} />
  </>;
}
function ConnectedSidebarGoalList({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  const navigate = useNavigate();
  const currentProject = useContext(CurrentProjectContext);
  const model = useWorkspaceList(address.project);
  const explicit = !address.list ? routedTarget(address, model.items, currentProject, model.chats.data?.chats) : undefined;
  const current = explicit && explicit.kind !== 'new' ? targetKey(explicit) : '';
  const select = (item: WorkspaceItem) => {
    rememberTarget(item.target);
    onNavigate?.();
    navigate(workspaceHref(item.target, address.project));
  };
  return (
    <div className="shell-goal-list" role="region" aria-label={t('Goal 목록')}>
      <GoalList model={model} project={address.project} current={current} select={select} onNavigate={onNavigate} />
    </div>
  );
}
export function SidebarGoalList({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  if (!useOptionalWorkspaceSummaryStore()) return null;
  return <ConnectedSidebarGoalList address={address} onNavigate={onNavigate} />;
}
