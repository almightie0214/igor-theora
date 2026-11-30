import { useContext, useId, useRef } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, ReactNode } from 'react';
import type { Address, WorkspaceGroup } from '../../app/address';
import { t } from '../../app/language';
import { CurrentProjectContext, isCurrentTabClick, useNavigate } from '../../app/navigation';
import { ConsoleDataContext } from '../../data';
import { useProjectPrefix } from '../../header/HeaderServices';
import { CountBadge, Icon, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useMedia } from '../../shell/environment';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { groupHref, href as workspaceHref, rememberTarget, routedTarget } from './navigation';
import { isProjectExpanded, projectDisplayName, readableProjects } from './projectExpand';
import type { ProjectExpandedMap } from './projectExpand';
import { useWorkspaceReorder } from './reorder';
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

export type ListGroup = {
  id: WorkspaceGroup;
  label: string;
  items: readonly WorkspaceItem[];
};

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
  if (item.progress) return `${item.progress.done}/${item.progress.total}`;
  if (item.reasons.includes('design_ready')) return t('등록 대기');
  if (item.reasons.includes('design_ask')) return item.notices.some(n => n.ask === 'revise') ? t('초안 수정') : t('초안 작성');
  if (item.reasons.includes('human_question') || item.reasons.includes('choice')) return t('질문');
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
export function itemGoalNumber(item: WorkspaceItem, projects: readonly ProjectPrefix[]) {
  if (!item.seq) return '';
  const id = item.target.kind === 'goal' ? item.target.goal : item.chat?.goal ?? '';
  return goalLabel({ project: item.target.project, id, seq: item.seq }, projects);
}
export function itemTitle(item: WorkspaceItem) {
  return item.title || (item.target.kind === 'chat' ? t('새 대화') : item.target.project);
}
function ConnectedProjectPrefixText({ projectId, projects }: {
  projectId: string; projects: readonly ProjectPrefix[];
}) {
  const prefix = useProjectPrefix(projectId);
  return <>{prefix || projects.find(entry => entry.id === projectId)?.prefix || 'G'}</>;
}
export function ProjectPrefixText({ projectId, projects }: {
  projectId: string; projects: readonly ProjectPrefix[];
}) {
  const hasStore = Boolean(useContext(ConsoleDataContext));
  if (hasStore) return <ConnectedProjectPrefixText projectId={projectId} projects={projects} />;
  return <>{projects.find(entry => entry.id === projectId)?.prefix || 'G'}</>;
}
type WorkspaceReorder = ReturnType<typeof useWorkspaceReorder>;

export function goalItemId(item: WorkspaceItem): string {
  return item.target.kind === 'goal' ? item.target.goal : item.key;
}
function ReorderHandle() {
  return (
    <button
      type="button"
      className="workspace-reorder-handle"
      data-reorder-handle=""
      aria-label={t('순서 이동')}
      title={t('순서 이동')}
    >
      <Icon name="grip" />
    </button>
  );
}
function reorderVisualState(reorder: WorkspaceReorder, spec: ReorderRowSpec) {
  const active = reorder.drag?.groupId === spec.groupId;
  return {
    dragging: active && reorder.drag?.fromKey === spec.itemKey ? true : undefined,
    dropPosition: active && reorder.drag?.overKey === spec.itemKey ? (reorder.drag?.position ?? undefined) : undefined,
  };
}
function ReorderRow({ reorder, spec, children }: {
  reorder: WorkspaceReorder; spec: ReorderRowSpec; children: ReactNode;
}) {
  return (
    <div
      className="workspace-reorder-row"
      data-reorder-row={spec.groupId}
      onPointerDownCapture={event => reorder.beginPointer(event, spec)}
      onKeyDown={event => reorder.handleKeyDown(event, spec)}
    >
      {reorder.touchLayout && <ReorderHandle />}
      {children}
    </div>
  );
}
function ItemButton({ item, projects, current, select, showProjectChip, reorder }: {
  item: WorkspaceItem; projects: readonly ProjectPrefix[]; current: string;
  select: (item: WorkspaceItem) => void; showProjectChip: boolean; reorder?: WorkspaceReorder;
}) {
  const number = itemGoalNumber(item, projects);
  const meta = itemMeta(item);
  return (
    <SmallLabelButton
      className="workspace-choice"
      aria-current={item.key === current ? 'true' : undefined}
      onPress={() => {
        if (reorder?.consumeDragged()) return;
        select(item);
      }}
    >
      {item.target.kind === 'goal' && <ItemStatus item={item} />}
      {number && <span className="workspace-id">{number}</span>}
      <span className="workspace-choice-title" data-user>{itemTitle(item)}</span>
      {item.target.kind === 'chat' && item.chat && <ChatStatus chat={item.chat} />}
      {meta && <span className="workspace-meta">{meta}</span>}
      {showProjectChip && (
        <span className="workspace-project-chip" data-project-chip={item.target.project}>
          <ProjectPrefixText projectId={item.target.project} projects={projects} />
        </span>
      )}
    </SmallLabelButton>
  );
}
function itemReorderProps(reorder?: WorkspaceReorder, spec?: ReorderRowSpec) {
  if (!reorder || !spec) {
    return {
      liClass: undefined, rowClass: 'workspace-item-row', box: undefined, item: undefined,
      dragging: undefined, dropPosition: undefined, showHandle: false,
      onPointerDownCapture: undefined, onKeyDown: undefined, activeReorder: undefined,
    };
  }
  const { dragging, dropPosition } = reorderVisualState(reorder, spec);
  return {
    liClass: 'workspace-reorder-item', rowClass: 'workspace-reorder-row',
    box: spec.groupId, item: spec.itemKey, dragging, dropPosition,
    showHandle: reorder.touchLayout, activeReorder: reorder,
    onPointerDownCapture: (event: ReactPointerEvent<HTMLElement>) => reorder.beginPointer(event, spec),
    onKeyDown: (event: ReactKeyboardEvent<HTMLElement>) => reorder.handleKeyDown(event, spec),
  };
}
function Item({ item, projects, current, select, showProjectChip = false, reorder, reorderSpec }: {
  item: WorkspaceItem; projects: readonly ProjectPrefix[]; current: string;
  select: (item: WorkspaceItem) => void; showProjectChip?: boolean;
  reorder?: WorkspaceReorder; reorderSpec?: ReorderRowSpec;
}) {
  const row = itemReorderProps(reorder, reorderSpec);
  return (
    <li
      className={row.liClass}
      data-reorder-box={row.box}
      data-reorder-item={row.item}
      data-dragging={row.dragging}
      data-drop-position={row.dropPosition}
    >
      <div
        className={row.rowClass}
        data-reorder-row={row.box}
        onPointerDownCapture={row.onPointerDownCapture}
        onKeyDown={row.onKeyDown}
      >
        {row.showHandle && <ReorderHandle />}
        <ItemButton
          item={item}
          projects={projects}
          current={current}
          select={select}
          showProjectChip={showProjectChip}
          reorder={row.activeReorder}
        />
      </div>
    </li>
  );
}
type FollowLink = (to: string) => (event: ReactMouseEvent) => void;
function renderGroupRows({
  group, project, projects, current, select, follow, showProjectChip = false, reorder, order, setGoalOrder,
}: {
  group: ListGroup; project: string; projects: readonly ProjectPrefix[]; current: string;
  select: (item: WorkspaceItem) => void; follow: FollowLink; showProjectChip?: boolean;
  reorder?: WorkspaceReorder; order?: WorkspaceOrderSnapshot;
  setGoalOrder?: (projectId: string, next: readonly string[]) => void;
}): ReactNode[] {
  if (!group.items.length) return [];
  const reorderActive = Boolean(group.id === 'active' && project && reorder && order && setGoalOrder);
  const ordered = reorderActive
    ? orderByKeys(group.items, goalItemId, goalOrderFor(order!, project))
    : group.items;
  const visible = ordered.slice(0, GROUP_LIMIT);
  const allGoalIds = reorderActive ? ordered.map(goalItemId) : [];
  const visibleGoalIds = reorderActive ? visible.map(goalItemId) : [];
  const remaining = ordered.length - visible.length;
  const moreHref = groupHref(group.id, project);
  return [
    <li key={`group:${group.id}`}><h2 className="workspace-group">{group.label}<span>{ordered.length}</span></h2></li>,
    ...visible.map(item => (
      <Item
        key={item.key}
        item={item}
        projects={projects}
        current={current}
        select={select}
        showProjectChip={showProjectChip}
        reorder={reorderActive ? reorder : undefined}
        reorderSpec={reorderActive ? {
          groupId: `goals:${project}`,
          itemKey: goalItemId(item),
          visibleKeys: visibleGoalIds,
          allKeys: allGoalIds,
          onCommit: next => setGoalOrder!(project, next),
        } : undefined}
      />
    )),
    ...(remaining > 0 ? [
      <li key={`more:${group.id}`}>
        <a className="workspace-more" href={moreHref} onClick={follow(moreHref)}>
          {t('{0}개 더 보기', remaining)}
        </a>
      </li>,
    ] : []),
  ];
}
function projectGroupStats(entry: WorkspaceModel['coverage'][number], model: WorkspaceModel) {
  const projectId = entry.project;
  const active = model.active.filter(item => item.target.project === projectId);
  const designing = model.designing.filter(item => item.target.project === projectId);
  const recent = model.recent.filter(item => item.target.project === projectId);
  const designReady = Boolean(entry.chats && readConfirmed(model.chats));
  const recentReady = Boolean(entry.finished && readConfirmed(entry.finished.heads) && readConfirmed(entry.finished.history));
  return {
    name: projectDisplayName(projectId, model.projects),
    active,
    quiet: !active.length && !designing.length,
    designCount: designing.length > 0 || designReady ? designing.length : undefined,
    recentCount: recent.length > 0 || recentReady ? recent.length : undefined,
  };
}
function ProjectGroupItems({
  panelId, projectId, active, projects, current, select, follow, designCount, recentCount,
  reorder, order, setGoalOrder,
}: {
  panelId: string; projectId: string; active: readonly WorkspaceItem[];
  projects: readonly ProjectPrefix[]; current: string;
  select: (item: WorkspaceItem) => void; follow: FollowLink;
  designCount: number | undefined; recentCount: number | undefined;
  reorder: WorkspaceReorder; order: WorkspaceOrderSnapshot;
  setGoalOrder: (projectId: string, next: readonly string[]) => void;
}) {
  const orderedActive = orderByKeys(active, goalItemId, goalOrderFor(order, projectId));
  const allGoalIds = orderedActive.map(goalItemId);
  const visibleActive = orderedActive.slice(0, GROUP_LIMIT);
  const visibleGoalIds = visibleActive.map(goalItemId);
  const remainingActive = orderedActive.length - visibleActive.length;
  const activeMoreHref = groupHref('active', projectId);
  const designHref = groupHref('designing', projectId);
  const recentHref = groupHref('recent', projectId);
  return (
    <ul id={panelId} className="workspace-project-items">
      {visibleActive.map(item => (
        <Item
          key={item.key}
          item={item}
          projects={projects}
          current={current}
          select={select}
          reorder={reorder}
          reorderSpec={{
            groupId: `goals:${projectId}`,
            itemKey: goalItemId(item),
            visibleKeys: visibleGoalIds,
            allKeys: allGoalIds,
            onCommit: next => setGoalOrder(projectId, next),
          }}
        />
      ))}
      {remainingActive > 0 && (
        <li>
          <a className="workspace-more" href={activeMoreHref} onClick={follow(activeMoreHref)}>
            {t('{0}개 더 보기', remainingActive)}
          </a>
        </li>
      )}
      <li>
        <a className="workspace-project-link" href={designHref} onClick={follow(designHref)}>
          <span>{t('설계 중')}</span>
          {designCount !== undefined && <span className="workspace-meta">{designCount}</span>}
        </a>
      </li>
      <li>
        <a className="workspace-project-link" href={recentHref} onClick={follow(recentHref)}>
          <span>{t('최근 끝남')}</span>
          {recentCount !== undefined && <span className="workspace-meta">{recentCount}</span>}
        </a>
      </li>
    </ul>
  );
}
function ProjectGroupRow({
  entry, model, current, select, follow, expanded, onToggle,
  projectIds, reorder, order, setProjectOrder, setGoalOrder,
}: {
  entry: WorkspaceModel['coverage'][number]; model: WorkspaceModel; current: string;
  select: (item: WorkspaceItem) => void; follow: FollowLink;
  expanded: boolean; onToggle: (projectId: string, next: boolean) => void;
  projectIds: readonly string[]; reorder: WorkspaceReorder; order: WorkspaceOrderSnapshot;
  setProjectOrder: (next: readonly string[]) => void;
  setGoalOrder: (projectId: string, next: readonly string[]) => void;
}) {
  const panelId = useId();
  const projectId = entry.project;
  const { name, active, quiet, designCount, recentCount } = projectGroupStats(entry, model);
  const projectSpec: ReorderRowSpec = {
    groupId: 'projects',
    itemKey: projectId,
    visibleKeys: projectIds,
    allKeys: projectIds,
    onCommit: setProjectOrder,
  };
  const { dragging, dropPosition } = reorderVisualState(reorder, projectSpec);
  return (
    <li
      className="workspace-project-group"
      data-project-row={projectId}
      data-reorder-box="projects"
      data-reorder-item={projectId}
      data-dragging={dragging}
      data-drop-position={dropPosition}
    >
      <ReorderRow reorder={reorder} spec={projectSpec}>
        <SmallLabelButton
          className="workspace-project-toggle"
          aria-expanded={expanded}
          aria-controls={panelId}
          onPress={() => {
            if (reorder.consumeDragged()) return;
            onToggle(projectId, !expanded);
          }}
        >
          <Icon name="down" className="workspace-project-chevron" />
          <Icon name="folder" />
          <span className="workspace-choice-title" data-user>{name}</span>
          <span className="workspace-meta">{quiet ? t('조용함') : t('진행 {0}', active.length)}</span>
        </SmallLabelButton>
      </ReorderRow>
      {expanded && (
        <ProjectGroupItems
          panelId={panelId}
          projectId={projectId}
          active={active}
          projects={model.projects}
          current={current}
          select={select}
          follow={follow}
          designCount={designCount}
          recentCount={recentCount}
          reorder={reorder}
          order={order}
          setGoalOrder={setGoalOrder}
        />
      )}
    </li>
  );
}
function AllProjectsList({
  model, current, select, follow, expanded, setExpanded, reorder, order, setProjectOrder, setGoalOrder,
}: {
  model: WorkspaceModel; current: string; select: (item: WorkspaceItem) => void; follow: FollowLink;
  expanded: ProjectExpandedMap; setExpanded: (projectId: string, expanded: boolean) => void;
  reorder: WorkspaceReorder; order: WorkspaceOrderSnapshot;
  setProjectOrder: (next: readonly string[]) => void;
  setGoalOrder: (projectId: string, next: readonly string[]) => void;
}) {
  const projects = orderByKeys(readableProjects(model), entry => entry.project, order.projects);
  const projectIds = projects.map(entry => entry.project);
  const attentionGroup: ListGroup = { id: 'attention', label: t('답이 필요함'), items: model.attention };
  const unresolvedGroup: ListGroup = { id: 'unresolved', label: t('미확인'), items: model.unresolved };
  return (
    <ul className="workspace-list-items">
      {renderGroupRows({
        group: attentionGroup, project: '', projects: model.projects, current, select, follow, showProjectChip: true,
      })}
      {projects.length > 0 && (
        <li key="group:projects"><h2 className="workspace-group">{t('프로젝트')}<span>{projects.length}</span></h2></li>
      )}
      {projects.map(entry => (
        <ProjectGroupRow
          key={`project:${entry.project}`}
          entry={entry}
          model={model}
          current={current}
          select={select}
          follow={follow}
          expanded={isProjectExpanded(entry.project, expanded)}
          onToggle={setExpanded}
          projectIds={projectIds}
          reorder={reorder}
          order={order}
          setProjectOrder={setProjectOrder}
          setGoalOrder={setGoalOrder}
        />
      ))}
      {renderGroupRows({
        group: unresolvedGroup, project: '', projects: model.projects, current, select, follow,
      })}
    </ul>
  );
}
function GoalListHead({ create, importCard }: { create?: () => void; importCard?: ReactNode }) {
  if (!create && !importCard) return null;
  return (
    <div className="workspace-list-head">
      {create && <SmallLabelButton icon="plus" variant="primary" onPress={create}>{t('새 Goal 대화')}</SmallLabelButton>}
      {importCard}
    </div>
  );
}
export function GoalList({ model, project = '', current, select, create, importCard, onNavigate }: {
  model: WorkspaceModel; project?: string; current: string; select: (item: WorkspaceItem) => void;
  create?: () => void; importCard?: ReactNode; onNavigate?: () => void;
}) {
  const navigate = useNavigate();
  const listRef = useRef<HTMLDivElement>(null);
  const touchLayout = useMedia('(hover: none), (pointer: coarse)');
  const reorder = useWorkspaceReorder(listRef, touchLayout);
  const { expanded, setExpanded } = useWorkspaceProjectExpanded();
  const { order, setProjectOrder, setGoalOrder } = useWorkspaceOrder();
  const follow: FollowLink = to => event => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    navigate(to);
    onNavigate?.();
  };
  const groups = listGroups(model), items = displayedItems(model), unconfirmed = recentUnconfirmed(model);
  const settledEmpty = !items.length && !model.loading && !unconfirmed && !hasUnreadFinishedGoals(model);
  return <>
    <GoalListHead create={create} importCard={importCard} />
    {model.failed && <Callout kind="warning">{t('일부 자료 미확인')}{model.failureDetail ? ` · ${model.failureDetail}` : ''}</Callout>}
    {settledEmpty && <p className="workspace-empty">{model.failed ? t('불러온 Goal이 없습니다.') : t('Goal이 없습니다.')}</p>}
    <div ref={listRef} className="workspace-list-body" data-reordering={reorder.drag ? 'true' : undefined}>
      {!project ? (
        <AllProjectsList
          model={model}
          current={current}
          select={select}
          follow={follow}
          expanded={expanded}
          setExpanded={setExpanded}
          reorder={reorder}
          order={order}
          setProjectOrder={setProjectOrder}
          setGoalOrder={setGoalOrder}
        />
      ) : (
        <ul className="workspace-list-items">
          {groups.flatMap(group => renderGroupRows({
            group, project, projects: model.projects, current, select, follow, reorder, order, setGoalOrder,
          }))}
        </ul>
      )}
    </div>
    {model.loading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
    {unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    <a className="workspace-history" href={model.history.href} onClick={follow(model.history.href)}>{t('작업 이력에서 더 보기')}</a>
  </>;
}

function ConnectedSidebarGoalList({ address, onNavigate }: { address: Address; onNavigate?: () => void }) {
  const navigate = useNavigate();
  const currentProject = useContext(CurrentProjectContext);
  const model = useWorkspaceList(address.project);
  const explicit = !address.list
    ? routedTarget(address, model.items, currentProject, model.chats.data?.chats)
    : undefined;
  const current = explicit && explicit.kind !== 'new' ? targetKey(explicit) : '';
  const select = (item: WorkspaceItem) => {
    rememberTarget(item.target);
    navigate(workspaceHref(item.target, address.project));
    onNavigate?.();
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
