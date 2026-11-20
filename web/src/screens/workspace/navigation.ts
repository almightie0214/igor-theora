import { useContext, useEffect, useState } from 'react';
import type { Address } from '../../app/address';
import { CurrentProjectContext, useAddress, useNavigate } from '../../app/navigation';
import { readPreference, useMedia, writePreference } from '../../shell/environment';
import { targetKey } from './types';
import type { WorkspaceItem, WorkspaceTarget } from './types';

export type Target = WorkspaceTarget | { kind: 'new'; project: string };
export type Pane = 'progress' | 'chat';

export function href(target: Target, listProject = target.project): string {
  const query = new URLSearchParams({ project: listProject });
  if (target.project !== listProject) query.set('source', target.project);
  if (target.kind === 'goal') return `/goal/${encodeURIComponent(target.goal)}?${query}`;
  if (target.kind === 'chat') return `/design/${target.chat}?${query}`;
  if (target.kind === 'new') return `/design?${query}`;
  query.set('notice', target.notice);
  return `/?${query}`;
}

/** Resolve only explicit addresses. Root defaults and list intent are not URL targets. */
export function routedTarget(address: Address, items: readonly WorkspaceItem[], currentProject: string): Target | undefined {
  // An empty list filter means all projects; an empty explicit source means the startup project.
  const project = address.query.has('source') ? address.source || currentProject : address.project || currentProject;
  const goal = /^\/goal\/([^/]+)$/.exec(address.path ?? '')?.[1];
  if (goal) return { kind: 'goal', project, goal };
  if (address.chatId) {
    const linked = items.find(item => item.target.project === project && String(item.chat?.id) === address.chatId);
    return linked?.target ?? { kind: 'chat', project, chat: Number(address.chatId) };
  }
  if (address.path === '/design') return { kind: 'new', project };
  const notice = address.query.get('notice');
  if (address.path === '/' && notice) return { kind: 'notice', project, notice };
}

const memoryKey = (project: string) => `workspace:last-goal:${project}`;
function remember(target: Target | undefined) {
  if (target?.kind !== 'goal') return;
  writePreference(memoryKey(target.project), targetKey(target));
  if (target.project) writePreference(memoryKey(''), targetKey(target));
}
function defaultGoal(project: string, items: readonly WorkspaceItem[], defaults: readonly WorkspaceItem[]) {
  const belongs = (item: WorkspaceItem) => item.target.kind === 'goal' && (!project || item.target.project === project);
  const saved = readPreference(memoryKey(project));
  return (items.find(item => belongs(item) && targetKey(item.target) === saved) ?? defaults.find(belongs))?.target;
}
function rootSelection(url: string, project: string, phone: boolean, items: readonly WorkspaceItem[], defaults: readonly WorkspaceItem[]) {
  const list = phone || window.history.state?.theoraWorkspaceList === true;
  return { url, target: list ? undefined : defaultGoal(project, items, defaults), allowDefault: !list };
}

/** Selection never navigates on resize. A root visit latches its own list/default intent. */
export function useSelection(items: readonly WorkspaceItem[], defaults: readonly WorkspaceItem[] = items) {
  const address = useAddress(), navigate = useNavigate(), phone = useMedia('(width < 760px)');
  const currentProject = useContext(CurrentProjectContext);
  const project = address.project, url = address.url.href;
  const [root, setRoot] = useState(() => rootSelection(url, project, phone, items, defaults));
  let current = root;
  if (root.url !== url) {
    current = rootSelection(url, project, phone, items, defaults);
    setRoot(current);
  } else if (!root.target && root.allowDefault) {
    const target = defaultGoal(project, items, defaults);
    if (target) { current = { ...root, target }; setRoot(current); }
  }
  const explicit = routedTarget(address, items, currentProject);
  const isRoot = address.path === '/' && !address.list;
  const target = explicit ?? (isRoot ? current.target : undefined);
  useEffect(() => { remember(target); }, [target]);
  function select(next: Target) {
    remember(next);
    navigate(href(next, project));
  }
  function back() {
    const to = new URL(`/?${new URLSearchParams({ project })}`, url).href;
    setRoot({ url: to, target: undefined, allowDefault: false });
    navigate(to);
    // List intent belongs to this history entry, not the last-Goal preference.
    window.history.replaceState({ ...window.history.state, theoraWorkspaceList: true }, '');
  }
  return { target, project, listVisible: !target, select, back, href,
    initialPane: (address.path?.startsWith('/design') ? 'chat' : 'progress') as Pane };
}
