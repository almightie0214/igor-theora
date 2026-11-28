import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { CountBadge, Icon, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { goalLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { readConfirmed } from './types';
import type { ChatSummary, WorkspaceItem, WorkspaceModel } from './types';

function listGroups(model: WorkspaceModel) {
  return [
    [t('답이 필요함'), model.attention], [t('진행 중'), model.active], [t('설계 중'), model.designing],
    [t('최근 끝남'), model.recent], [t('미확인'), model.unresolved],
  ] as const;
}
/** Default selection and rendering consume exactly this order and bounded membership.
 * Unobserved ended identities belong to history, not an unbounded extra group. */
export function displayedItems(model: WorkspaceModel) {
  return listGroups(model).flatMap(([, items]) => items);
}
function unknownActivity(item: WorkspaceItem, model: WorkspaceModel) {
  if (item.target.kind !== 'goal') return false;
  const target = item.target;
  const history = model.coverage.find(source => source.project === target.project)?.finished?.history.data;
  const listed = history?.groups.some(group => group.project === target.project && group.goal === target.goal);
  // Outside a successful bounded page is older coverage, not a missing timestamp.
  return listed || model.history.ranges.find(range => range.project === target.project)?.hasMore !== true;
}
function recentUnconfirmed(model: WorkspaceModel) {
  return model.coverage.some(({ snapshot, finished }) => snapshot && finished && (!readConfirmed(finished.heads) || !readConfirmed(finished.history)))
    || model.unknownRecent.some(item => unknownActivity(item, model));
}
export function ItemStatus({ item }: { item: WorkspaceItem }) {
  return item.status ? <StatusIndicator status={item.status as Status} /> : <span>{t('미확인')}</span>;
}
function meta(item: WorkspaceItem) {
  if (item.reasons.includes('design_stalled')) return t('검토 멈춤');
  if (item.progress) return `${item.progress.done}/${item.progress.total}`;
  if (item.reasons.includes('design_ready')) return t('등록 대기');
  if (item.reasons.includes('design_ask')) return item.notices.some(n => n.ask === 'revise') ? t('초안 수정') : t('초안 작성');
  if (item.reasons.includes('human_question') || item.reasons.includes('choice')) return t('질문');
  if (item.chat?.has_draft) return t('초안');
  return '';
}
function ChatStatus({ chat }: { chat: ChatSummary }) {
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
function itemGoalNumber(item: WorkspaceItem, projects: readonly ProjectPrefix[]) {
  if (!item.seq) return '';
  const id = item.target.kind === 'goal' ? item.target.goal : item.chat?.goal ?? '';
  return goalLabel({ project: item.target.project, id, seq: item.seq }, projects);
}
function Item({ item, projects, current, select }: {
  item: WorkspaceItem; projects: readonly ProjectPrefix[]; current: string; select: (item: WorkspaceItem) => void;
}) {
  const number = itemGoalNumber(item, projects);
  return <li><SmallLabelButton className="workspace-choice" aria-current={item.key === current ? 'true' : undefined}
    onPress={() => select(item)}>
    {item.target.kind === 'goal' && <ItemStatus item={item} />}
    {number && <span className="workspace-id">{number}</span>}
    <span className="workspace-choice-title" data-user>{item.title || (item.target.kind === 'chat' ? t('새 대화') : item.target.project)}</span>
    {item.target.kind === 'chat' && item.chat && <ChatStatus chat={item.chat} />}
    <span className="workspace-meta">{meta(item)}</span>
  </SmallLabelButton></li>;
}
export function GoalList({ model, current, select, create, importCard }: {
  model: WorkspaceModel; current: string; select: (item: WorkspaceItem) => void; create: () => void; importCard: ReactNode;
}) {
  const groups = listGroups(model), items = displayedItems(model), unconfirmed = recentUnconfirmed(model);
  const settledEmpty = !items.length && !model.loading && !unconfirmed;
  return <><div className="workspace-list-head"><SmallLabelButton icon="plus" variant="primary" onPress={create}>{t('새 Goal 대화')}</SmallLabelButton>{importCard}</div>
    {settledEmpty && <p className="workspace-empty">{model.failed ? t('불러온 Goal이 없습니다.') : t('Goal이 없습니다.')}</p>}
    <ul>{groups.flatMap(([label, group]) => group.length ? [
      <li key={`group:${label}`}><h2 className="workspace-group">{label}<span>{group.length}</span></h2></li>,
      ...group.map(item => <Item key={item.key} item={item} projects={model.projects} current={current} select={select} />),
    ] : [])}</ul>
    {model.loading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
    {unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    <a className="workspace-history" href={model.history.href}>{t('작업 이력에서 더 보기')}</a>
  </>;
}
