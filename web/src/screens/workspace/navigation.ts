import { useContext, useEffect, useLayoutEffect, useState } from 'react';
import type { Address, WorkspaceGroup } from '../../app/address';
import { CurrentProjectContext, useAddress, useNavigate } from '../../app/navigation';
import { readPreference, useMedia, writePreference } from '../../shell/environment';
import { useOptionalWorkspaceSummaryStore } from './summary';
import { targetKey } from './types';
import { resolveTaskRef } from '../detail/navigation';
import type { ChatSummary, WorkspaceItem, WorkspaceTarget } from './types';

export type Target = WorkspaceTarget | { kind: 'new'; project: string };
export type Pane = 'progress' | 'chat';

export function groupHref(group: WorkspaceGroup, project = ''): string {
  const query = new URLSearchParams();
  if (project) query.set('project', project);
  query.set('group', group);
  return `/?${query}`;
}

export function href(target: Target, listProject = target.project): string {
  const query = new URLSearchParams({ project: listProject });
  if (target.project !== listProject) query.set('source', target.project);
  if (target.kind === 'goal') return `/goal/${encodeURIComponent(target.goal)}?${query}`;
  if (target.kind === 'chat') return `/design/${target.chat}?${query}`;
  if (target.kind === 'new') return `/design?${query}`;
  query.set('notice', target.notice);
  return `/?${query}`;
}

function linkedChatTarget(id: string, project: string, items: readonly WorkspaceItem[], chats: readonly ChatSummary[]): Target {
  const linked = items.find(item => item.target.project === project && String(item.chat?.id) === id);
  if (linked) return linked.target;
  const chat = chats.find(chat => chat.project === project && String(chat.id) === id);
  return chat?.goal ? { kind: 'goal', project, goal: chat.goal } : { kind: 'chat', project, chat: Number(id) };
}
/** An empty list filter means all projects; an empty explicit source means the startup project. */
export function targetProject(address: Address, currentProject: string): string {
  return address.query.has('source') ? address.source || currentProject : address.project || currentProject;
}
/** Resolve only explicit addresses. Root defaults and list intent are not URL targets. */
export function routedTarget(address: Address, items: readonly WorkspaceItem[], currentProject: string, chats: readonly ChatSummary[] = []): Target | undefined {
  const project = targetProject(address, currentProject);
  const task = resolveTaskRef(address, currentProject);
  if (task) return { kind: 'goal', project: task.project, goal: task.goal };
  const goal = /^\/goal\/([^/]+)$/.exec(address.path ?? '')?.[1];
  if (goal) return { kind: 'goal', project, goal };
  if (address.chatId) return linkedChatTarget(address.chatId, project, items, chats);
  if (address.path === '/design') return { kind: 'new', project };
  const notice = address.query.get('notice');
  if (address.path === '/' && notice) return { kind: 'notice', project, notice };
}

const memoryKey = (project: string) => `workspace:last-goal:${project}`;
export function rememberTarget(target: Target | undefined) {
  if (target?.kind !== 'goal') return;
  writePreference(memoryKey(target.project), targetKey(target));
  if (target.project) writePreference(memoryKey(''), targetKey(target));
}
export function defaultGoal(project: string, items: readonly WorkspaceItem[], defaults: readonly WorkspaceItem[]) {
  const belongs = (item: WorkspaceItem) => item.target.kind === 'goal' && (!project || item.target.project === project);
  const saved = readPreference(memoryKey(project));
  return (items.find(item => belongs(item) && targetKey(item.target) === saved) ?? defaults.find(belongs))?.target;
}
function rootSelection(url: string, project: string, phone: boolean, items: readonly WorkspaceItem[], defaults: readonly WorkspaceItem[]) {
  const list = phone || window.history.state?.theoraWorkspaceList === true;
  return { url, target: list ? undefined : defaultGoal(project, items, defaults), allowDefault: !list };
}

function usePublishActiveSelection(url: string, target: Target | undefined) {
  const summary = useOptionalWorkspaceSummaryStore();
  const activeTarget = target && target.kind !== 'new' ? target : undefined;
  useLayoutEffect(() => {
    if (!summary) return;
    return summary.registerActiveSelection(url, activeTarget);
  }, [summary, url, activeTarget]);
}

/** Selection never navigates on resize. A root visit latches its own list/default intent. */
export function useSelection(items: readonly WorkspaceItem[], defaults: readonly WorkspaceItem[] = items, supplied?: Address, chats: readonly ChatSummary[] = []) {
  const browser = useAddress(), address = supplied ?? browser, navigate = useNavigate(), phone = useMedia('(width < 760px)');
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
  const explicit = routedTarget(address, items, currentProject, chats);
  const isRoot = address.path === '/' && !address.list && !address.group;
  const target = explicit ?? (isRoot ? current.target : undefined);
  useEffect(() => { rememberTarget(target); }, [target]);
  usePublishActiveSelection(url, target);
  function select(next: Target) {
    rememberTarget(next);
    navigate(href(next, project));
  }
  function back() {
    const to = new URL(`/?${new URLSearchParams({ project })}`, url).href;
    setRoot({ url: to, target: undefined, allowDefault: false });
    navigate(to);
    // List intent belongs to this history entry, not the last-Goal preference.
    window.history.replaceState({ ...window.history.state, theoraWorkspaceList: true }, '');
  }
  return { target, project, listVisible: !target && !address.group, select, back, href,
    initialPane: (address.path?.startsWith('/design') ? 'chat' : 'progress') as Pane };
}
