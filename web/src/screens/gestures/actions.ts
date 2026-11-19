import type { Address } from '../../app/address';
import type { Action } from './recognition';
import type { Candidate } from './input';

export async function runGesture(action: Action, candidate: Candidate, signal: AbortSignal, service: {
  address: Address; navigate: (path: string) => void; settle: () => Promise<boolean>;
  leave: (request: { signal: AbortSignal }) => Promise<void>;
}) {
  const current = () => !signal.aborted && candidate.address === location.href && !document.hidden && candidate.target.isConnected;
  if (!current()) return;
  if (action === 'reload') { await service.leave({ signal }); return; }
  if (action === 'top' || action === 'bottom') {
    const box = candidate.box;
    if (box?.isConnected) box.scrollTop = action === 'top' ? 0 : Math.max(0, box.scrollHeight - box.clientHeight);
    return;
  }
  const settled = await service.settle();
  if (!settled || !current()) return;
  if (action === 'back' || action === 'forward') { history[action](); return; }
  service.navigate(gesturePath(action, service.address));
}
export function gesturePath(action: Exclude<Action, 'reload' | 'top' | 'bottom' | 'back' | 'forward'>, address: Address) {
  if (action === 'tasks' || action === 'done') {
    const query = new URLSearchParams(address.query);
    // Only the list's scope and search belong to a new list, not a detail's identity.
    const list = new URLSearchParams();
    for (const key of ['project', 'q', 'page']) if (query.has(key)) list.set(key, query.get(key)!);
    if (address.list === action && query.has('view')) list.set('view', query.get('view')!);
    if (!list.has('project') && address.project) list.set('project', address.project);
    return '/' + action + (list.size ? '?' + list : '');
  }
  if (action === 'new-chat') {
    const source = address.source || address.project;
    return '/design' + (source ? '?source=' + encodeURIComponent(source) : '');
  }
  return '/' + action;
}
