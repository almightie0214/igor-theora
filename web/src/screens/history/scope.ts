import { useContext, useSyncExternalStore } from 'react';
import { readAddress } from '../../app/address';
import { CurrentProjectContext } from '../../app/navigation';
import { useConsoleData } from '../../data';
import type { ConsoleStore } from '../../data/store';

type Scope = { project: string; epoch: number; current: string; listeners: Set<() => void> };
const scopes = new WeakMap<ConsoleStore, Scope>();
const events = ['theora:navigate', 'popstate', 'hashchange'];

// Activity disconnects hidden effects. Observe selection for the store's lifetime,
// including selections made while history is behind a detail or another screen.
function scopeFor(store: ConsoleStore, current: string): Scope {
  const saved = scopes.get(store);
  if (saved) { saved.current = current; return saved; }
  const read = () => readAddress(new URL(window.location.href), { currentProject: current }).project;
  const scope: Scope = { project: read(), epoch: 0, current, listeners: new Set() };
  scopes.set(store, scope);
  const weak = new WeakRef(scope);
  const observe = () => {
    const target = weak.deref();
    if (!target) { events.forEach(event => window.removeEventListener(event, observe)); return; }
    const selected: unknown = window.history.state?.theoraSelectedProject;
    const project = readAddress(new URL(window.location.href), {
      currentProject: target.current, selectedProject: typeof selected === 'string' ? selected : '',
    }).project;
    if (project === target.project) return;
    target.project = project;
    target.epoch++;
    target.listeners.forEach(listener => listener());
  };
  events.forEach(event => window.addEventListener(event, observe));
  return scope;
}
export function useScopeEpoch() {
  const store = useConsoleData(), current = useContext(CurrentProjectContext);
  const scope = scopeFor(store, current);
  return useSyncExternalStore(listener => {
    scope.listeners.add(listener);
    return () => { scope.listeners.delete(listener); };
  }, () => scope.epoch, () => scope.epoch);
}
