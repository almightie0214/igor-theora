import { t } from '../../app/language';
import type { ConsoleState, SourceSnapshot } from '../../data';
import type { Project } from '../../header/HeaderServices';
import { taskLabel } from '../detail/labels';

export type Notice = {
  key: string; kind: string; title?: string; text?: string; at?: string; project_name?: string;
  goal?: string; draft?: string; task?: string; seq?: number; task_title?: string; chat?: number; run?: number;
  instruction?: string; reason?: string; ask?: string; source_turn_id?: number; revision?: number; id?: string;
  url?: string;
};
export type InboxRow = Notice & { project: string; projectName: string; identity: string; label: string };
export const occurrence = (project: string, key: string) => JSON.stringify([project, key]);
export function inboxRows(state: ConsoleState, projects: readonly Project[]): InboxRow[] {
  const readable = projects.length ? projects.filter(project => !project.error) : Object.keys(state.sources).map(id => ({ id, name: id }));
  return readable.flatMap(project => {
    const source = state.sources[project.id];
    return ((source?.inbox ?? []) as readonly Notice[]).map(notice => ({ ...notice, project: project.id,
      projectName: notice.project_name || String(source?.project?.name || project.name),
      identity: occurrence(project.id, notice.key), label: noticeTitle(notice, source),
    }));
  });
}
function noticeTitle(notice: Notice, source?: SourceSnapshot) {
  const task = source?.tasks?.find(task => task.goal === notice.goal && task.id === notice.task);
  const title = notice.title || '';
  const label = { seq: task?.seq || notice.seq, title: String(task?.title || notice.task_title || title) };
  if (notice.kind === 'human_question' && notice.chat) return [taskLabel(label, false), notice.title].filter(Boolean).join(' · ');
  if (notice.task) return taskLabel(label);
  return notice.kind === 'engine_stopped' ? title.replace(/^🛑 /, '') : title;
}
const kindNames: Record<string, string> = {
  failure_choice: '실패 처리', human_question: '질문', blocked: '막힘', retro: '자가개선', design_ready: '설계 등록',
  design_stalled: '검토 멈춤', engine_stopped: '엔진 정지', auth_paused: '계정', push_failed: '전송 실패',
};
export function noticeKind(notice: Notice) {
  if (notice.kind === 'design_ask') return notice.ask === 'revise' ? t('초안 수정') : t('초안 작성');
  return kindNames[notice.kind] ? t(kindNames[notice.kind]) : notice.kind;
}
export function noticeBody(notice: Notice) {
  const full = notice.kind === 'human_question'
    ? notice.chat ? '' : [notice.text, notice.instruction, notice.reason].filter(Boolean).join('\n') : notice.text || '';
  return { full, preview: notice.kind === 'human_question' ? full : full.split('\n').slice(0, 2).join('\n') };
}
export function noticePath(row: InboxRow): string | undefined {
  const query = new URLSearchParams({ source: row.project });
  if (row.chat && ['human_question', 'design_ready', 'design_ask', 'design_stalled'].includes(row.kind)) return `/design/${row.chat}?${query}`;
  if (row.task) {
    if (row.kind === 'failure_choice') query.set('run', String(row.run));
    return `/task/${encodeURIComponent(row.goal || '')}/${encodeURIComponent(row.task)}?${query}`;
  }
  if (row.kind === 'auth_paused') return '/settings/accounts';
  return row.url && /^https?:\/\//i.test(row.url) ? row.url : undefined;
}
export function dismissLabel(row: InboxRow) {
  return [t('알림 지우기'), row.projectName, row.label || row.key].join(' · ');
}
