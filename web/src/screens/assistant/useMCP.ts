import { useEffect, useRef, useState } from 'react';
import { useApi, useDataSelector, usePanelRevision } from '../../data';
import type { MCPServer } from './types';

export function useMCP() {
  const api = useApi(), project = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, ['login']);
  const [servers, setServers] = useState<MCPServer[]>([]), [error, setError] = useState(''), [loading, setLoading] = useState(true);
  const writes = useRef(0);
  const update = (change: (rows: MCPServer[]) => MCPServer[]) => { writes.current++; setServers(change); };
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController(), before = writes.current;
    void api.get<{ servers: MCPServer[] }>('/api/mcp', { signal: controller.signal }).then(data => {
      if (before === writes.current) { setServers(data.servers); setError(''); }
      setLoading(false);
    }).catch(failure => { if (!controller.signal.aborted && before === writes.current) { setError(failure.message); setLoading(false); } });
    return () => controller.abort();
  }, [api, visible, revision]);
  return { servers, update, error, loading };
}
