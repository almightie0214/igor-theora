import { normalizeListQuery } from '../../app/address';
import type { Address } from '../../app/address';
import type { DetailTab, TaskTarget } from './types';
import type { DetailTaskRef } from './tabs';

const maxInt64 = '9223372036854775807';
const validTabs: readonly DetailTab[] = ['log', 'task', 'decision', 'goal'];
const taskLocalParams = ['run', 'decision', 'tab', 'raw'] as const;

function positiveInt64(value: string | null): string {
  if (!value || !/^[1-9]\d*$/.test(value) || value.length > maxInt64.length) return '';
  if (value.length === maxInt64.length && value > maxInt64) return '';
  return value;
}

export function readDecisionQuery(query: URLSearchParams): string {
  return positiveInt64(query.get('decision'));
}

export function readTabQuery(query: URLSearchParams): DetailTab | undefined {
  const value = query.get('tab');
  return validTabs.find(tab => tab === value);
}

export function readRawQuery(query: URLSearchParams): boolean {
  const value = query.get('raw');
  return value === '1' || value === 'true';
}

/**
 * Resolve the canonical Task source separately from the list filter `project`.
 * Explicit `source` always wins; omitted or empty `source` falls back to the
 * starting project context, and only then to `address.project`.
 */
export function resolveTaskRef(address: Address, currentProject = ''): DetailTaskRef | null {
  if (!address.goal || !address.taskId) return null;
  const project = address.source || currentProject || address.project;
  if (!project) return null;
  return { project, goal: address.goal, task: address.taskId };
}

/** Build a Task detail href from the current address, stripping Task-local params while preserving list context. */
export function taskDetailHref(target: TaskTarget, current: Address): string {
  const cleaned = new URLSearchParams(current.query);
  for (const key of taskLocalParams) cleaned.delete(key);
  cleaned.set('source', target.project);
  // A direct Task entry stays direct; only list/workspace producers establish a return context.
  if (!current.taskId) cleaned.set('from', current.list ?? 'workspace');
  const from = cleaned.get('from');
  if (from === 'tasks' || from === 'done' || from === 'decisions') normalizeListQuery(cleaned, from);
  return `/task/${encodeURIComponent(target.goal)}/${encodeURIComponent(target.id)}?${cleaned}`;
}

/** Build the return href to the originating list screen, preserving list query params and stripping detail-only params. */
export function listReturnHref(current: Address): string {
  const list = current.list ?? 'tasks';
  const params = new URLSearchParams(current.query);
  params.delete('source');
  params.delete('from');
  for (const key of taskLocalParams) params.delete(key);
  normalizeListQuery(params, list, current.boardView);
  const path = list === 'done' ? '/done' : list === 'decisions' ? '/decisions' : '/tasks';
  const search = params.toString();
  return search ? `${path}?${search}` : path;
}

/** Keep same-Task raw viewing and list context while clearing entry overrides for a tab being left. */
export function tabDetailHref(current: Address, tab: DetailTab, raw: boolean): string {
  const params = new URLSearchParams(current.query);
  params.set('tab', tab);
  if (tab !== 'log') params.delete('run');
  if (tab !== 'decision') params.delete('decision');
  if (raw) params.set('raw', '1');
  else params.delete('raw');
  const search = params.toString();
  return search ? `${current.url.pathname}?${search}` : current.url.pathname;
}

/** Update the current Task detail URL for raw log viewing; enabling raw clears run/decision entry overrides. */
export function rawDetailHref(current: Address, raw: boolean): string {
  const params = new URLSearchParams(current.query);
  if (raw) {
    params.set('raw', '1');
    params.delete('run');
    params.delete('decision');
    params.set('tab', 'log');
  } else {
    params.delete('raw');
  }
  const search = params.toString();
  return search ? `${current.url.pathname}?${search}` : current.url.pathname;
}
