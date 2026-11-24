import { createContext, useContext, useLayoutEffect, useMemo, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { panelRevision, useConsoleData, useDataSelector } from '../../data';
import type { ConsoleState, ConsoleStore, SourceSnapshot } from '../../data';
import { reconcile } from '../../data/merge';
import { useWorkspaceFinished } from './finished';
import { workspaceModel } from './model';
import { useRead } from './useRead';
import { readConfirmed, unread } from './types';
import type { DesignList, ReadState, SourceInfo, WorkspaceInput, WorkspaceModel } from './types';

const chatTables = ['design_chats', 'design_turns', 'design_drafts', 'runs', 'events', 'goals', 'tasks', 'projects'];
const emptyRead = unread<DesignList>();
const noopSubscribe = () => () => {};

function sameRead(a: ReadState<DesignList>, b: ReadState<DesignList>) {
  return a === b || (a.phase === b.phase && a.fresh === b.fresh && a.confirmed === b.confirmed
    && a.error === b.error && a.data === b.data);
}
function sameProjects(a: readonly SourceInfo[], b: readonly SourceInfo[]) {
  return a === b || (a.length === b.length && a.every((item, i) => item.id === b[i].id && item.error === b[i].error));
}
function sourceSliceChanged(prev: SourceSnapshot | undefined, next: SourceSnapshot | undefined) {
  if (prev === next) return false;
  if (!prev || !next) return true;
  return prev.goals !== next.goals || prev.tasks !== next.tasks || prev.graph_tasks !== next.graph_tasks
    || prev.inbox !== next.inbox || prev.design_choices !== next.design_choices;
}
function projectChatsView(chats: ReadState<DesignList>, project: string) {
  return {
    confirmed: readConfirmed(chats),
    settled: Boolean(chats.data) || chats.phase === 'error',
    error: chats.error,
    partial: chats.data?.partial,
    registry_error: chats.data?.registry_error,
    source: chats.data?.projects?.find(entry => entry.id === project),
    chats: chats.data?.chats?.filter(chat => chat.project === project) ?? [],
  };
}

class WorkspaceSummaryStore {
  private projects: readonly SourceInfo[];
  private chats: ReadState<DesignList> = emptyRead;
  private visible: boolean;
  private sources: Readonly<Record<string, SourceSnapshot>>;
  private input: WorkspaceInput;
  private model: WorkspaceModel;
  private listeners = new Set<() => void>();
  private unsubscribe?: () => void;

  constructor(private store: ConsoleStore, projects: readonly SourceInfo[]) {
    this.projects = projects;
    const state = store.getSnapshot();
    this.visible = state.visible;
    this.sources = state.sources;
    this.input = { projects: this.projects, sources: this.sources, visible: this.visible, chats: this.chats, finished: {} };
    this.model = workspaceModel(this.input);
  }
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) {
      this.unsubscribe = this.store.subscribe(this.observe);
      this.refreshFromStore();
    }
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) {
        this.unsubscribe?.();
        this.unsubscribe = undefined;
      }
    };
  };
  getModel = () => {
    if (!this.unsubscribe) this.refreshFromStore();
    return this.model;
  };
  getInput = () => {
    if (!this.unsubscribe) this.refreshFromStore();
    return this.input;
  };
  select<T>(fn: (model: WorkspaceModel) => T): () => T {
    let lastModel: WorkspaceModel | undefined;
    let value: T;
    return () => {
      const model = this.getModel();
      if (lastModel !== model) { value = reconcile(value, fn(model)); lastModel = model; }
      return value;
    };
  }
  selectInput(project: string): () => WorkspaceInput {
    if (!project) return this.getInput;
    let cached: WorkspaceInput | undefined;
    let lastProjects: readonly SourceInfo[] = [];
    let lastSource: SourceSnapshot | undefined;
    let lastChatsView: ReturnType<typeof projectChatsView> | undefined;
    return () => {
      const input = this.getInput();
      const filtered = input.projects.filter(item => item.id === project);
      const source = input.sources[project];
      const chatsView = reconcile(lastChatsView, projectChatsView(input.chats, project));
      if (!cached || cached.visible !== input.visible || lastChatsView !== chatsView
        || !sameProjects(lastProjects, filtered) || sourceSliceChanged(lastSource, source)) {
        lastProjects = filtered;
        lastSource = source;
        lastChatsView = chatsView;
        cached = { projects: filtered, sources: source ? { [project]: source } : {}, visible: input.visible, chats: input.chats, finished: {} };
      }
      return cached;
    };
  }
  selectModel(project: string): () => WorkspaceModel {
    const readInput = this.selectInput(project);
    let lastInput: WorkspaceInput | undefined;
    let cached: WorkspaceModel | undefined;
    return () => {
      const input = readInput();
      if (lastInput !== input || !cached) { lastInput = input; cached = workspaceModel({ ...input, project }); }
      return cached;
    };
  }
  setRead(projects: readonly SourceInfo[], chats: ReadState<DesignList>) {
    const nextProjects = sameProjects(this.projects, projects) ? this.projects : projects;
    const nextChats = sameRead(this.chats, chats) ? this.chats : chats;
    if (nextProjects === this.projects && nextChats === this.chats) return;
    this.projects = nextProjects;
    this.chats = nextChats;
    const state = this.store.getSnapshot();
    this.visible = state.visible;
    this.sources = state.sources;
    this.recompute();
    this.notify();
  }
  private storeChanged(state: ConsoleState) {
    if (state.visible !== this.visible) return true;
    if (state.sources === this.sources) return false;
    return this.projects.some(project => sourceSliceChanged(this.sources[project.id], state.sources[project.id]));
  }
  private refreshFromStore() {
    const state = this.store.getSnapshot();
    if (!this.storeChanged(state)) return false;
    this.visible = state.visible;
    this.sources = state.sources;
    this.recompute();
    return true;
  }
  private observe = () => { if (this.refreshFromStore()) this.notify(); };
  private recompute() {
    this.input = { projects: this.projects, sources: this.sources, visible: this.visible, chats: this.chats, finished: {} };
    this.model = workspaceModel(this.input);
  }
  private notify() { this.listeners.forEach(listener => listener()); }
}

const SummaryContext = createContext<WorkspaceSummaryStore | null>(null);

function SummarySync({ summary, projects }: { summary: WorkspaceSummaryStore; projects: readonly SourceInfo[] }) {
  const ids = useMemo(() => projects.filter(project => !project.error).map(project => project.id), [projects]);
  const currentProject = useDataSelector(state => state.currentProject);
  const visible = useDataSelector(state => state.visible);
  const revision = useDataSelector(state => JSON.stringify(ids.map(id => [id,
    panelRevision(state, id, chatTables), state.sources[id]?.design_choices, state.sources[id]?.inbox])));
  const key = `chats:${currentProject}`;
  // /api/design is a global list; it rejects project/filter parameters.
  const reads = useRead<DesignList>(ids.length ? [{ key, path: '/api/design', revision }] : [], visible, mergeDesignList);
  const chats = reads[key] ?? emptyRead;
  useLayoutEffect(() => { summary.setRead(projects, chats); }, [summary, projects, chats]);
  return null;
}

/** Shell lifetime, not workspace-screen lifetime: auxiliary routes see the same obligations.
 * The shell only reads the chat list; heads/history belong to the visible list. */
export function WorkspaceSummaryProvider({ projects, children }: { projects: readonly SourceInfo[]; children: ReactNode }) {
  const store = useConsoleData();
  const [summary] = useState(() => new WorkspaceSummaryStore(store, projects));
  return <SummaryContext value={summary}>
    <SummarySync summary={summary} projects={projects} />
    {children}
  </SummaryContext>;
}

/** A failed source keeps its earlier rows; other sources' newer rows stand. */
function mergeDesignList(next: DesignList, previous?: DesignList): DesignList {
  const failed = new Set(next.projects?.filter(source => source.error).map(source => source.id));
  return { ...next, chats: [...next.chats ?? [], ...previous?.chats.filter(chat => failed.has(chat.project)) ?? []] };
}

function useSummaryStore() {
  const store = useContext(SummaryContext);
  if (!store) throw new Error('WorkspaceSummaryProvider is required');
  return store;
}
export function useWorkspaceSummarySelector<T>(select: (model: WorkspaceModel) => T): T {
  const summary = useSummaryStore();
  const read = useMemo(() => summary.select(select), [summary, select]);
  return useSyncExternalStore(summary.subscribe, read, read);
}
export function useWorkspaceAttentionCount(): number {
  const summary = useContext(SummaryContext);
  const read = () => summary ? summary.getModel().attentionCount : 0;
  return useSyncExternalStore(summary ? summary.subscribe : noopSubscribe, read, read);
}
/** The shell badge and the conversation tab read this; it never activates the list screen. */
export function useWorkspaceSummary(project = '') {
  const summary = useSummaryStore();
  const read = useMemo(() => (project ? summary.selectModel(project) : summary.getModel), [summary, project]);
  return useSyncExternalStore(summary.subscribe, read, read);
}
/** The visible list requests bounded history/heads; the shell never activates them offscreen. */
export function useWorkspaceList(project = '') {
  const summary = useSummaryStore();
  const read = useMemo(() => summary.selectInput(project), [summary, project]);
  const input = useSyncExternalStore(summary.subscribe, read, read);
  const finished = useWorkspaceFinished(input.projects);
  return useMemo(() => workspaceModel({ ...input, project, finished }), [input, project, finished]);
}
