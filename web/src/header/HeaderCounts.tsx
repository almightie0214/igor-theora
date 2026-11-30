import { useCallback } from 'react';
import { t } from '../app/language';
import { useAddress } from '../app/navigation';
import { useDataSelector } from '../data';
import type { ConsoleState } from '../data';
import { StatusIndicator } from '../parts/controls';
import { useHeaderProjects } from './HeaderServices';

export type ListCounts = { running: number; blocked: number; pending: number; done: number };

export function useListCounts(): ListCounts | undefined {
  const address = useAddress(), { projects } = useHeaderProjects();
  const select = useCallback((state: ConsoleState) => {
    if (address.list === 'tasks' && address.search) return undefined;
    const selected = projects.filter(project => !project.error && (!address.project || project.id === address.project));
    const values = selected.map(project => state.sources[project.id]?.counts as Record<string, number> | undefined);
    if (!values.length || values.some(value => !value)) return undefined;
    return values.reduce<ListCounts>((total, value) => ({
      running: total.running + (value?.running ?? 0), blocked: total.blocked + (value?.blocked ?? 0),
      pending: total.pending + (value?.pending ?? 0) + (value?.ready ?? 0), done: total.done + (value?.done ?? 0),
    }), { running: 0, blocked: 0, pending: 0, done: 0 });
  }, [address.list, address.search, address.project, projects]);
  return useDataSelector(select);
}

export function HeaderCounts({ counts }: { counts: ListCounts | undefined }) {
  const address = useAddress();
  return <div className="header-counts">
    <span><StatusIndicator status="running" /><strong>{counts?.running ?? '—'}</strong></span>
    <span><StatusIndicator status="blocked" /><strong>{counts?.blocked ?? '—'}</strong></span>
    <span><StatusIndicator status="pending" /><strong>{counts?.pending ?? '—'}</strong></span>
    <a href={'/done?project=' + encodeURIComponent(address.project)}>{t('완료')} {counts?.done ?? '—'}</a>
  </div>;
}
