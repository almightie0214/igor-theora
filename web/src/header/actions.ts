import { createContext, useContext } from 'react';
import type { ApiClient } from '../data';

export type ActionInput = { project?: string; body?: object };
export class Actions {
  private definitions = new Map<string, (input: ActionInput) => unknown>();
  private busy = false;
  constructor(private api: ApiClient) {}
  register(name: string, action: (input: ActionInput) => unknown) {
    if (this.definitions.has(name)) throw new Error('action is already registered: ' + name);
    this.definitions.set(name, action);
    return () => { this.definitions.delete(name); };
  }
  posted(name: string, path = '/' + name.replace('-', '/')) {
    return this.register(name, ({ project, body = {} }) => this.api.post(path, body, { project }));
  }
  async run(name: string, input: ActionInput = {}) {
    const action = this.definitions.get(name);
    if (!action || this.busy) return;
    this.busy = true;
    try { return await action(input); }
    finally { this.busy = false; }
  }
}
export const ActionsContext = createContext<Actions | null>(null);
export function useActions() {
  const actions = useContext(ActionsContext);
  if (!actions) throw new Error('HeaderServices is required');
  return actions;
}
