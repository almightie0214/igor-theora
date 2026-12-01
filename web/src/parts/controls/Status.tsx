import type { ReactNode } from 'react';
import { t } from '../../app/language';
import './status.css';

export type TaskStatus = 'pending' | 'ready' | 'running' | 'blocked' | 'done' | 'paused' | 'closed';
export function taskStatus(task: { status: TaskStatus; execution?: { active?: boolean; stopping?: boolean } }): TaskStatus {
  if (task.execution?.active) return 'running';
  if (task.execution && task.status === 'running' && !task.execution.stopping) return 'pending';
  return task.status === 'ready' ? 'pending' : task.status;
}
export type Status = TaskStatus | 'open' | 'warn';
export function statusLabel(status: Status) {
  const labels = {
    pending: t('대기'), ready: t('대기'), running: t('실행 중'), blocked: t('막힘'),
    done: t('완료'), paused: t('일시정지'), closed: t('닫힘'), open: t('열림'), warn: t('경고'),
  };
  return labels[status];
}
const tones = {
  pending: 'pending', ready: 'pending', paused: 'pending', closed: 'pending',
  running: 'running', blocked: 'blocked', done: 'done', open: 'ready', warn: 'warn',
};
export function StatusIndicator({ status, label, appearance = 'inline' }: {
  status: Status; label?: string; appearance?: 'inline' | 'badge' | 'tag';
}) {
  return <span className="control-status" data-tone={tones[status]} data-appearance={appearance}>
    <span className="control-status-dot" aria-hidden="true" />{label ?? statusLabel(status)}
  </span>;
}
export function Badge({ children }: { children: ReactNode }) {
  return <span className="control-badge">{children}</span>;
}
export function CountBadge({ count, label }: { count: number; label?: string }) {
  if (count <= 0) return null;
  return <span className="control-count" role={label ? 'img' : undefined} aria-label={label}>{count}</span>;
}
