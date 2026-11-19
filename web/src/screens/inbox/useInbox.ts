import { useCallback, useMemo, useState } from 'react';
import { useApi, useDataSelector } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import type { Project } from '../../header/HeaderServices';
import { inboxRows } from './model';
import type { InboxRow } from './model';
import type { ConsoleState } from '../../data';

export function useInbox() {
  const api = useApi(), { projects, error: registryError } = useHeaderProjects();
  const scope = JSON.stringify(projects);
  const select = useMemo(() => {
    const included = JSON.parse(scope) as Project[];
    return (state: ConsoleState) => inboxRows(state, included);
  }, [scope]);
  const rows = useDataSelector(select);
  const [local, setLocal] = useState(() => ({ rows, hidden: new Set<string>() }));
  const [error, setError] = useState('');
  // A reflected absence retires the optimistic key so a later occurrence can reappear.
  if (local.rows !== rows) {
    const present = new Set(rows.map(row => row.identity));
    setLocal({ rows, hidden: new Set([...local.hidden].filter(key => present.has(key))) });
  }
  const shown = rows.filter(row => !local.hidden.has(row.identity));
  const dismiss = useCallback((selected: readonly InboxRow[]) => {
    setError('');
    setLocal(current => ({ ...current, hidden: new Set([...current.hidden, ...selected.map(row => row.identity)]) }));
    const groups = new Map<string, InboxRow[]>();
    for (const row of selected) groups.set(row.project, [...groups.get(row.project) ?? [], row]);
    for (const [project, items] of groups) {
      void api.post('/inbox/dismiss', { keys: items.map(row => row.key) }, { project }).catch(failure => {
        const failed = new Set(items.map(row => row.identity));
        setLocal(current => ({ ...current, hidden: new Set([...current.hidden].filter(key => !failed.has(key))) }));
        setError(String(failure.message));
      });
    }
  }, [api]);
  return { rows, shown, dismiss, error: error || registryError };
}
