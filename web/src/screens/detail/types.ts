import type { TaskStatus } from '../../parts/controls/Status';

export type DetailTab = 'log' | 'task' | 'decision' | 'goal';
export type ExecutionControl = { available: boolean; generation: number; auto_start?: boolean };
export type ExecutionState = { generation?: number; selected?: boolean; active?: boolean; stopping?: boolean; state?: string };
export type ExecutionAction = 'start' | 'stop' | 'restart' | 'auto' | 'priority';
export type TaskAction = 'start' | 'stop' | 'restart';
export type GroupStatus = 'pending' | 'running';
export type ExecutionTarget = {
  project: string; goal?: string; id?: string; seq?: number; compare?: boolean;
  execution_scope?: 'task' | 'tasks' | 'goal' | 'project' | 'priority';
  execution_control?: ExecutionControl; execution?: ExecutionState;
  targets?: readonly string[]; goals?: readonly string[];
};
export type Task = ExecutionTarget & {
  id: string; goal: string; title: string; status: TaskStatus;
  project_name?: string; goal_title?: string; goal_seq?: number; goal_review?: boolean;
  closed?: boolean; blocked_reason?: string;
};
export type Goal = { id: string; project: string; title: string; seq?: number; compare?: boolean };
export type ExecutionDecoration = { execution_pending: ExecutionAction | ''; execution_busy: boolean; execution_error: string; execution_key: string };
export type CommandResult = { sent: boolean; accepted: boolean | null; generation: number | null; error: Error | null };
export type GroupResult = {
  total: number; sent: number; accepted: number; refused: number; unconfirmed: number; unsent: number;
  failed: { project: string; target: string; reason: string; accepted: boolean | null } | null;
};
export type TaskTarget = { project: string; goal: string; id: string; seq?: number };
export type LatestTarget = (ref: TaskTarget) => ExecutionTarget | null | undefined;
