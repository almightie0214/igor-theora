import { useEffect, useState, useSyncExternalStore } from 'react';
import { ApiError, useApi, usePanelRevision } from '../../data';
import type { ApiClient, TaskRef } from '../../data';

const tables = ['events', 'runs'];
type State = { text?: string; loading: boolean; error?: string };
class RawReader {
  private state: State = { loading: false };
  private listeners = new Set<() => void>();
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = () => this.state;
  private publish(state: State) { this.state = state; this.listeners.forEach(listener => listener()); }
  load(api: ApiClient, ref: TaskRef) {
    const controller = new AbortController();
    this.publish({ text: this.state.text, loading: true });
    void api.getText(`/log/${encodeURIComponent(ref.goal)}/${encodeURIComponent(ref.task)}`, { project: ref.project, signal: controller.signal }).then(text => {
      if (!controller.signal.aborted) this.publish({ text, loading: false });
    }, error => {
      if (controller.signal.aborted) return;
      this.publish({ text: this.state.text, loading: false,
        error: error instanceof ApiError && error.kind === 'cancelled' ? undefined : String(error.message) });
    });
    return () => { controller.abort(); this.publish({ ...this.state, loading: false }); };
  }
}
export function useRawLog(ref: TaskRef, active: boolean, address: string) {
  const api = useApi(), revision = usePanelRevision(ref.project, tables);
  const [reader] = useState(() => new RawReader()), [retry, setRetry] = useState(0);
  const { project, goal, task } = ref;
  const state = useSyncExternalStore(reader.subscribe, reader.get, reader.get);
  useEffect(() => {
    if (active) return reader.load(api, { project, goal, task });
  }, [reader, api, project, goal, task, active, address, revision, retry]);
  return { ...state, retry: () => setRetry(value => value + 1) };
}
