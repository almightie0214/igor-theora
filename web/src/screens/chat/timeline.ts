import type { Row } from '../../data';
import { t } from '../../app/language';
import { taskLabel } from '../board/model';
import type { Turn } from './types';
import type { InboxItem } from '../workspace/types';

export type TaskNews = { key: string; at: string; text: string; href: string };
export type TimelineItem = { kind: 'turn'; key: string; at: string; turn: Turn } | { kind: 'news'; key: string; at: string; news: TaskNews };
const date = (value: unknown): value is string => typeof value === 'string' && Number.isFinite(Date.parse(value));
export function taskNews(tasks: readonly Row[], project: string, goal?: string): TaskNews[] {
  if (!goal) return [];
  return tasks.filter(task => task.goal === goal).flatMap(task => {
    const href = `/task/${encodeURIComponent(goal)}/${encodeURIComponent(task.id)}?source=${encodeURIComponent(project)}`;
    const name = taskLabel(task);
    const notices: TaskNews[] = [];
    if (task.status === 'done' && date(task.updated_at)) {
      notices.push({ key: `${task.id}:done:${task.updated_at}`, at: task.updated_at, href,
        text: [name, String(task.title ?? ''), t('완료')].filter(Boolean).join(' · ') });
    }
    const questions = task.human_questions as readonly { seq: number; at: string }[] | undefined;
    for (const question of questions ?? []) if (date(question.at)) notices.push({ key: `question:${question.seq}`,
      at: question.at, href, text: [name, String(task.title ?? ''), t('질문')].filter(Boolean).join(' · ') });
    return notices;
  });
}
/** Inbox dismissal intentionally removes the corresponding conversation news too. */
export function failureNews(inbox: readonly InboxItem[], project: string, goal?: string): TaskNews[] {
  if (!goal) return [];
  return inbox.flatMap(notice => {
    if (notice.kind !== 'failure_choice' || notice.goal !== goal || !date(notice.at)) return [];
    const task = String(notice.task);
    return [{ key: `failure:${notice.key ?? `${task}:${notice.run}`}`, at: notice.at,
      text: String(notice.text), href: `/task/${encodeURIComponent(goal)}/${encodeURIComponent(task)}?source=${encodeURIComponent(project)}` }];
  });
}
export function timeline(turns: readonly Turn[], news: readonly TaskNews[]): TimelineItem[] {
  const items: TimelineItem[] = turns.map(turn => ({ kind: 'turn', key: `turn:${turn.id}`, at: turn.created_at ?? '', turn }));
  items.push(...news.map(item => ({ kind: 'news' as const, key: `news:${item.key}`, at: item.at, news: item })));
  return items.sort((a, b) => (Date.parse(a.at) || 0) - (Date.parse(b.at) || 0));
}
