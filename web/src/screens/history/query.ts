import { useEffect, useState } from 'react';
import type { Address } from '../../app/address';
import { t } from '../../app/language';
import { useApi, useDataSelector, useRoundRead } from '../../data';
import type { ConsoleState } from '../../data/store';
import { defaultOrder } from './types';
import type { DonePage, Order } from './types';

const tables = ['tasks', 'goals', 'runs'];
function revision(state: ConsoleState, project: string) {
  return JSON.stringify(Object.entries(state.signals).sort(([a], [b]) => a.localeCompare(b)).map(([id, signal]) =>
    [id, signal.tables.projects, ...(!project || project === id ? [signal.base, ...tables.map(table => signal.tables[table])] : [])]));
}
export function useHistoryPage(address: Address, order: Order | undefined, selected: ReadonlyMap<string, string>) {
  const api = useApi();
  const visible = useDataSelector(state => state.visible);
  const stamp = useDataSelector(state => revision(state, address.project));
  const [retry, setRetry] = useState(0);
  const [last, setLast] = useState<{ data: DonePage; confirmedAt?: string }>();
  const effective = order ?? defaultOrder;
  const query = new URLSearchParams({ project: address.project, q: address.search, view: address.doneView,
    sort: effective.sort, dir: effective.dir, page: String(address.page) });
  selected.forEach((_, key) => query.append('goal', key));
  const path = '/api/project-done?' + query;
  const state = useRoundRead<DonePage>({
    target: path,
    signal: stamp,
    visible,
    refresh: retry,
    run: signal => api.get<DonePage>(path, { signal }),
  });
  const confirmedAt = state.updatedAt ? new Date(state.updatedAt).toISOString() : undefined;
  if (state.data && state.data !== last?.data) setLast({ data: state.data, confirmedAt });
  return {
    data: state.data ?? last?.data,
    error: state.error?.message ?? '',
    pending: state.running,
    visible,
    confirmedAt: confirmedAt ?? last?.confirmedAt,
    retry: () => setRetry(count => count + 1),
  };
}
export function partialMessage(data?: DonePage) {
  if (!data) return '';
  const errors = [data.registry_error, ...data.projects.filter(project => project.error)
    .map(project => `${project.name || project.id}: ${project.error}`)].filter(Boolean).join(' · ');
  return errors || data.partial ? t('일부 프로젝트 조회 불가: {0}', errors || '—') : '';
}
export function useHistoryClock(visible: boolean) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!visible) return;
    const update = () => setNow(Date.now());
    const timer = window.setInterval(update, 60_000);
    // Re-entry refreshes relative labels immediately, not one minute later.
    const frame = window.requestAnimationFrame(update);
    return () => { window.clearInterval(timer); window.cancelAnimationFrame(frame); };
  }, [visible]);
  return now;
}
