import { useEffect, useState } from 'react';
import type { Address } from '../../app/address';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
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
  const [data, setData] = useState<DonePage>();
  const [confirmedAt, setConfirmedAt] = useState<string>();
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const [pending, setPending] = useState(true);
  const effective = order ?? defaultOrder;
  const query = new URLSearchParams({ project: address.project, q: address.search, view: address.doneView,
    sort: effective.sort, dir: effective.dir, page: String(address.page) });
  selected.forEach((_, key) => query.append('goal', key));
  const path = '/api/project-done?' + query;
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    // Defer progress publication with the request; Activity cleanup can cancel it first.
    void Promise.resolve().then(() => {
      if (controller.signal.aborted) return;
      setPending(true);
      return api.get<DonePage>(path, { signal: controller.signal }).then(response => {
        if (!controller.signal.aborted) { setData(response); setConfirmedAt(new Date().toISOString()); setError(''); }
      }, error => { if (!controller.signal.aborted) setError(String(error.message)); })
        .finally(() => { if (!controller.signal.aborted) setPending(false); });
    });
    return () => controller.abort();
  }, [api, path, stamp, visible, retry]);
  return { data, error, pending, visible, confirmedAt, retry: () => setRetry(count => count + 1) };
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
