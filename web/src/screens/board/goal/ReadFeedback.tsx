import { t } from '../../../app/language';
import type { FinishedHeads } from '../../../data/finished';
import { Callout } from '../../../parts/surfaces';
import type { TableGroup } from '../../../parts/table';
import type { BoardRow } from '../TaskCells';
import { groupKey } from './model';
import type { TaskRead } from './reads';

function notice(key: string, label: string, error?: string, at?: string): TableGroup<BoardRow> {
  return { type: 'group', id: groupKey('notice', key), label, rows: [], collapsible: false,
    actions: <span role="status" className="goal-board-feedback">{error
      ? <Callout kind="error">{t('불러오지 못함 — 다시 펼치세요')} · {error}
        {at && <span> · {t('마지막 확인 {0}', new Date(at).toLocaleString())}</span>}</Callout>
      : t('불러오는 중…')}</span>,
  };
}
export function headFeedback(project: string, name: string, heads?: FinishedHeads, at?: string) {
  return heads?.rows && !heads.loading && !heads.error ? null : notice(`heads:${project}`, name, heads?.error?.message, at);
}
export function taskFeedback(key: string, label: string, read?: TaskRead) {
  if (read?.rows && !read.loading && !read.error) return null;
  return notice(`tasks:${key}`, label, read?.error, read?.at);
}
export function initialFeedback() { return notice('initial', ''); }
export function LoadingGoals() {
  return <div className="board-loading" role="status" aria-label={t('불러오는 중')}><span /><span /><span /></div>;
}
