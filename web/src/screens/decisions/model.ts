import { langCode, t } from '../../app/language';
import type { Status } from '../../parts/controls';
import { DECISION_PAGE_SIZE } from './types';
import type { DecisionRow, DecisionSortField, DecisionSortOrder, DecisionView } from './types';

const maxInt64 = '9223372036854775807';

export function isPositiveSeq(value: string | null | undefined): value is string {
  if (!value || !/^[1-9]\d*$/.test(value) || value.length > maxInt64.length) return false;
  return value.length < maxInt64.length || value <= maxInt64;
}

export function decisionVerdictLabel(value: string): string {
  switch (value) {
    case 'waiting': return t('대기');
    case 'running': return t('실행 중');
    case 'ok': return t('통과');
    case 'redirect': return t('변경 요청');
    case 'error': return t('실패');
    case 'unrecorded': return t('미기록');
    case 'answer': return t('답변');
    case 'human': return t('사람 판단 필요');
    default: return t('미확인');
  }
}

export function decisionVerdictTone(value: string): Status {
  switch (value) {
    case 'running': return 'running';
    case 'ok':
    case 'answer': return 'done';
    case 'redirect':
    case 'human': return 'warn';
    case 'error': return 'blocked';
    default: return 'pending';
  }
}

export function compareDecisionSeq(left: string, right: string): number {
  if (/^\d+$/.test(left) && /^\d+$/.test(right)) {
    const a = BigInt(left);
    const b = BigInt(right);
    return a > b ? 1 : a < b ? -1 : 0;
  }
  return left.localeCompare(right, langCode, { numeric: true });
}

function rowSortValue(row: DecisionRow, field: DecisionSortField): string {
  switch (field) {
    case 'seq': return row.seq;
    case 'goal': return row.goal_title || row.goal;
    case 'task': return row.task_title || row.task;
    case 'situation': return row.situation;
    case 'choice': return row.choice;
    case 'verdict': return decisionVerdictLabel(row.verdict);
    case 'at': return row.at;
  }
}

export function sortDecisionRows(rows: readonly DecisionRow[], order?: DecisionSortOrder): DecisionRow[] {
  if (!order) return [...rows];
  const { column, direction } = order;
  const sign = direction === 'descending' ? -1 : 1;
  return [...rows].sort((a, b) => {
    const x = rowSortValue(a, column);
    const y = rowSortValue(b, column);
    const diff = column === 'seq'
      ? compareDecisionSeq(x, y)
      : String(x).localeCompare(String(y), langCode, { numeric: true });
    return diff * sign;
  });
}

export function nextDecisionSort(current: DecisionSortOrder | undefined, field: DecisionSortField): DecisionSortOrder | undefined {
  if (current?.column !== field) return { column: field, direction: 'ascending' };
  if (current.direction === 'ascending') return { column: field, direction: 'descending' };
  return undefined;
}

export function decisionTotalPages(total: number): number {
  return Math.max(1, Math.ceil(total / DECISION_PAGE_SIZE));
}

export function decisionRunHref(item: Pick<DecisionView, 'project' | 'goal' | 'task'>, run: string): string {
  const query = new URLSearchParams({ source: item.project, run });
  return `/task/${encodeURIComponent(item.goal)}/${encodeURIComponent(item.task)}?${query}`;
}

export function decisionLinkHref(item: Pick<DecisionView, 'project' | 'goal' | 'task'>, seq: string): string {
  const query = new URLSearchParams({ source: item.project, decision: seq });
  return `/task/${encodeURIComponent(item.goal)}/${encodeURIComponent(item.task)}?${query}`;
}

export function decisionChatHref(chatId: string, project: string): string {
  const query = new URLSearchParams({ source: project });
  return `/design/${encodeURIComponent(chatId)}?${query}`;
}

export function decisionRowHref(
  row: Pick<DecisionRow, 'seq' | 'goal' | 'task'>,
  project: string,
  list: { search: string; page: number },
): string {
  const query = new URLSearchParams();
  query.set('project', project);
  query.set('source', project);
  query.set('from', 'decisions');
  if (list.search) query.set('q', list.search);
  if (list.page > 1) query.set('page', String(list.page));
  query.set('decision', row.seq);
  return `/task/${encodeURIComponent(row.goal)}/${encodeURIComponent(row.task)}?${query}`;
}

export function isChatLinkedInHistory(item: Pick<DecisionView, 'task_chat' | 'advice' | 'questions'>): boolean {
  if (!item.task_chat) return false;
  const advice = [
    ...(item.advice ?? []),
    ...(item.questions ?? []).flatMap(question => question.advice ?? []),
  ];
  return advice.some(entry => entry.human_question?.chat_id === item.task_chat);
}

export function tabEntries(
  rows: readonly DecisionRow[] | null,
  open: ReadonlySet<string>,
  items: ReadonlyMap<string, DecisionView | null>,
): DecisionRow[] {
  const list = rows ? [...rows] : [];
  const listed = new Set(list.map(row => row.seq));
  const extra: DecisionRow[] = [];
  for (const seq of open) {
    if (listed.has(seq)) continue;
    const loaded = items.get(seq);
    extra.push(loaded ?? {
      seq, goal: '', task: '', goal_title: '', task_title: '',
      situation: '', choice: '', verdict: 'unrecorded', at: '',
    });
  }
  return [...list, ...extra];
}

export function goalFilterOptions(options: readonly string[], selectedGoal: string): string[] {
  return [...new Set([...options, ...(selectedGoal ? [selectedGoal] : [])])];
}
