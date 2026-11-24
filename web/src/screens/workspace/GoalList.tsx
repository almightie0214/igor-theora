import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton, StatusIndicator } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { readConfirmed } from './types';
import type { WorkspaceItem, WorkspaceModel } from './types';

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
  if (item.progress) return `${item.progress.done}/${item.progress.total}`;
  if (item.reasons.includes('design_ready')) return t('등록 대기');
  if (item.reasons.includes('design_ask')) return item.notices.some(n => n.ask === 'revise') ? t('초안 수정') : t('초안 작성');
  if (item.reasons.includes('human_question') || item.reasons.includes('choice')) return t('질문');
  if (item.chat?.has_draft) return t('초안');
  return '';
}
function Item({ item, current, select }: { item: WorkspaceItem; current: string; select: (item: WorkspaceItem) => void }) {
  return <li><SmallLabelButton className="workspace-choice" aria-current={item.key === current ? 'true' : undefined}
    onPress={() => select(item)}>
    {item.target.kind === 'goal' && <ItemStatus item={item} />}
    {!!item.seq && <span className="workspace-id">G-{item.seq}</span>}
    <span className="workspace-choice-title" data-user>{item.title || (item.target.kind === 'chat' ? t('새 대화') : item.target.project)}</span>
    <span className="workspace-meta">{meta(item)}</span>
  </SmallLabelButton></li>;
}
export function GoalList({ model, current, select, create, importCard }: {
  model: WorkspaceModel; current: string; select: (item: WorkspaceItem) => void; create: () => void; importCard: ReactNode;
}) {
  const groups = listGroups(model), items = displayedItems(model), unconfirmed = recentUnconfirmed(model);
  const empty = !items.length && !model.loading && !model.failed && !unconfirmed;
  return <><div className="workspace-list-head"><SmallLabelButton icon="plus" variant="primary" onPress={create}>{t('새 Goal 대화')}</SmallLabelButton>{importCard}</div>
    {empty && <p className="workspace-empty">{t('Goal이 없습니다.')}</p>}
    <ul>{groups.flatMap(([label, group]) => group.length ? [
      <li key={`group:${label}`}><h2 className="workspace-group">{label}<span>{group.length}</span></h2></li>,
      ...group.map(item => <Item key={item.key} item={item} current={current} select={select} />),
    ] : [])}</ul>
    {model.loading && <p className="workspace-loading" role="status">{t('불러오는 중')}</p>}
    {unconfirmed && <p role="status">{t('최근 활동 미확인')}</p>}
    <a className="workspace-history" href={model.history.href}>{t('작업 이력에서 더 보기')}</a>
  </>;
}
