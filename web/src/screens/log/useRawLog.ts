import { useState } from 'react';
import { useApi, usePanelRevision, useRoundRead } from '../../data';
import type { TaskRef } from '../../data';

const tables = ['events', 'runs'];
export function useRawLog(ref: TaskRef, active: boolean, address: string) {
  // The raw-log request is scoped by Task ref only; an unrelated URL change is not an input to it.
  void address;
  const api = useApi(), revision = usePanelRevision(ref.project, tables);
  const [retry, setRetry] = useState(0);
  const { project, goal, task } = ref;
  const state = useRoundRead<string>({
    target: JSON.stringify([project, goal, task]),
    signal: revision,
    visible: active,
    refresh: retry,
    run: signal => api.getText(`/log/${encodeURIComponent(goal)}/${encodeURIComponent(task)}`, { project, signal }),
  });
  return { text: state.data, loading: state.running, error: state.running ? undefined : state.error?.message, retry: () => setRetry(value => value + 1) };
}
