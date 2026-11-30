import { useContext } from 'react';
import type { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import type { Address, WorkspaceGroup } from '../../app/address';
import { t } from '../../app/language';
import { CurrentProjectContext, isCurrentTabClick, useNavigate } from '../../app/navigation';
import { CountBadge, Icon, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { groupHref, href as workspaceHref, rememberTarget, routedTarget } from './navigation';
import { useOptionalWorkspaceSummaryStore, useWorkspaceList } from './summary';
import { readConfirmed, targetKey } from './types';
import type { ChatSummary, WorkspaceItem, WorkspaceModel } from './types';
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
function Item({ item, projects, current, select }: {
  item: WorkspaceItem; projects: readonly ProjectPrefix[]; current: string; select: (item: WorkspaceItem) => void;
}) {
  const number = itemGoalNumber(item, projects);
  return <li><SmallLabelButton className="workspace-choice" aria-current={item.key === current ? 'true' : undefined}
    onPress={() => select(item)}>
    {item.target.kind === 'goal' && <ItemStatus item={item} />}
    {number && <span className="workspace-id">{number}</span>}
    <span className="workspace-choice-title" data-user>{itemTitle(item)}</span>
    {item.target.kind === 'chat' && item.chat && <ChatStatus chat={item.chat} />}
    <span className="workspace-meta">{itemMeta(item)}</span>
  </SmallLabelButton></li>;
}
export function GoalList({ model, project = '', current, select, create, importCard, onNavigate }: {
  model: WorkspaceModel; project?: string; current: string; select: (item: WorkspaceItem) => void;
  create?: () => void; importCard?: ReactNode; onNavigate?: () => void;
}) {
  const navigate = useNavigate();
  const follow = (to: string) => (event: ReactMouseEvent) => {
    if (!isCurrentTabClick(event)) return;
    event.preventDefault();
    navigate(to);
    onNavigate?.();
  };
  const groups = listGroups(model), items = displayedItems(model), unconfirmed = recentUnconfirmed(model);
  const settledEmpty = !items.length && !model.loading && !unconfirmed;
  return <>
    {(create || importCard) && (
      <div className="workspace-list-head">
        {create && <SmallLabelButton icon="plus" variant="primary" onPress={create}>{t('새 Goal 대화')}</SmallLabelButton>}
        {importCard}
      </div>
    )}
    {model.failed && <Callout kind="warning">{t('일부 자료 미확인')}{model.failureDetail ? ` · ${model.failureDetail}` : ''}</Callout>}
    {settledEmpty && <p className="workspace-empty">{model.failed ? t('불러온 Goal이 없습니다.') : t('Goal이 없습니다.')}</p>}
    <ul className="workspace-list-items">{groups.flatMap(group => {
      if (!group.items.length) return [];
      const visible = group.items.slice(0, GROUP_LIMIT);
      const remaining = group.items.length - visible.length;
      const moreHref = groupHref(group.id, project);
      return [
        <li key={`group:${group.id}`}><h2 className="workspace-group">{group.label}<span>{group.items.length}</span></h2></li>,
        ...visible.map(item => <Item key={item.key} item={item} projects={model.projects} current={current} select={select} />),
        ...(remaining > 0 ? [
          <li key={`more:${group.id}`}>
            <a className="workspace-more" href={moreHref} onClick={follow(moreHref)}>
              {t('{0}개 더 보기', remaining)}
            </a>
          </li>,
        ] : []),
      ];
    })}</ul>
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
