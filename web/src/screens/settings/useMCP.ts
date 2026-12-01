import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { RoundReader, useApi, useDataSelector, usePanelRevision } from '../../data';
import type { MCPServer } from './mcp-types';

export function useMCP() {
  const api = useApi(), project = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, ['login']);
  const target = project || 'mcp';
  const [reader] = useState(() => new RoundReader<MCPServer[]>());
  const [session, setSession] = useState({ target, epoch: 1 });
  if (session.target !== target) setSession({ target, epoch: session.epoch + 1 });
  const epoch = session.target === target ? session.epoch : session.epoch + 1;
  const active = useRef({ epoch: 0, write: 0 });
  useEffect(() => {
    if (active.current.epoch !== epoch) active.current = { epoch, write: 0 };
    reader.sync({
      target,
      signal: revision,
      visible,
      run: async signal => {
        const before = active.current.write;
        try {
          const data = await api.get<{ servers: MCPServer[] }>('/api/mcp', { signal });
          if (active.current.epoch !== epoch || before !== active.current.write) {
            return reader.getSnapshot().data ?? [];
          }
          return data.servers;
        } catch (failure) {
          if (active.current.epoch !== epoch || before !== active.current.write) {
            return reader.getSnapshot().data ?? [];
          }
          throw failure;
        }
      },
    });
  }, [reader, api, target, epoch, revision, visible]);
  useEffect(() => () => reader.pause(), [reader]);
  useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);
  const state = reader.project(target, revision);
  const update = (change: (rows: MCPServer[]) => MCPServer[]) => {
    if (active.current.epoch !== epoch) return;
    active.current.write++;
    reader.update(rows => change(rows ?? []));
  };
  const loading = !state.data && !state.error;
  return { servers: state.data ?? [], update, error: state.error?.message ?? '', loading };
}
