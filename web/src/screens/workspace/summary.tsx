import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { panelRevision, useConsoleData, useDataSelector } from '../../data';
import type { ConsoleState, ConsoleStore, SourceSnapshot } from '../../data';
import { reconcile } from '../../data/merge';
import type { ProjectPrefix } from '../board/model';
import { useWorkspaceFinished } from './finished';
import { workspaceModel } from './model';
import { expandedProjectIds, projectHasRunningGoal, readExpandedProjects, writeExpandedProjects } from './projectExpand';
import type { ProjectExpandedMap } from './projectExpand';
import { readChatWidth, writeChatWidth } from './paneWidth';
import { PROJECT_ORDER_KEY, goalOrderKey, readOrder, writeOrder } from './viewOrder';
import { useRead } from './useRead';
import { readConfirmed, unread } from './types';
import type { DesignList, ReadState, SourceInfo, SourceReads, WorkspaceInput, WorkspaceModel, WorkspaceTarget } from './types';
import { ComposeOwnerContext } from '../chat/compose/owner';

const chatTables = ['design_chats', 'design_turns', 'design_drafts', 'runs', 'events', 'goals', 'tasks', 'projects'];
const emptyRead = unread<DesignList>();
const emptyFinished: Readonly<Record<string, SourceReads>> = {};
const emptyExpanded: ProjectExpandedMap = {};
const noopSubscribe = () => () => {};
const readNull = () => null;

export type WorkspaceOrderSnapshot = {
  readonly projects: readonly string[];
  readonly goals: Readonly<Record<string, readonly string[]>>;
};

export function goalOrderFor(snapshot: WorkspaceOrderSnapshot, projectId: string): readonly string[] {
  return Object.prototype.hasOwnProperty.call(snapshot.goals, projectId)
    ? snapshot.goals[projectId]
    : readOrder(goalOrderKey(projectId));
}

function sameRead<T>(a: ReadState<T>, b: ReadState<T>) {
  return a === b || (a.phase === b.phase && a.fresh === b.fresh && a.confirmed === b.confirmed
    && a.error === b.error && a.errorKind === b.errorKind && a.data === b.data);
}
function sameSourceReads(a: SourceReads | undefined, b: SourceReads | undefined) {
  return a === b || (Boolean(a && b) && sameRead(a!.heads, b!.heads) && sameRead(a!.history, b!.history));
}
function sameProjects(a: readonly SourceInfo[], b: readonly SourceInfo[]) {
  return a === b || (a.length === b.length && a.every((item, i) =>
    item.id === b[i].id && item.name === b[i].name && item.prefix === b[i].prefix && item.error === b[i].error));
}
function sameProjectMeta(a: readonly ProjectPrefix[], b: readonly ProjectPrefix[]) {
  return a === b || (a.length === b.length && a.every((item, i) =>
    item.id === b[i].id && item.name === b[i].name && item.prefix === b[i].prefix));
}
function sourceSliceChanged(prev: SourceSnapshot | undefined, next: SourceSnapshot | undefined) {
  if (prev === next) return false;
  if (!prev || !next) return true;
  return prev.goals !== next.goals || prev.tasks !== next.tasks || prev.graph_tasks !== next.graph_tasks
    || prev.inbox !== next.inbox || prev.design_choices !== next.design_choices
    || prev.finished?.goals !== next.finished?.goals
    || prev.project?.name !== next.project?.name;
}
function projectChatsView(chats: ReadState<DesignList>, project: string) {
  return {
    confirmed: readConfirmed(chats),
    settled: Boolean(chats.data) || chats.phase === 'error' || Boolean(chats.error),
    phaseError: chats.phase === 'error',
    unconfirmedAfterData: chats.data !== undefined && chats.confirmed === false,
    error: chats.error,
    partial: chats.data?.partial,
    registry_error: chats.data?.registry_error,
    source: chats.data?.projects?.find(entry => entry.id === project),
    prefixes: chats.data?.projects?.map(({ id, name, prefix }) => ({ id, name, prefix })),
    chats: chats.data?.chats?.filter(chat => chat.project === project) ?? [],
  };
}

type RegistryStatus = { pending: boolean; error: string; partial: boolean };
function scopedFlags(input: WorkspaceInput, project: string, filtered: readonly SourceInfo[]) {
  const scopeRegistry = !filtered.some(item => item.id === project);
  const streamError = Boolean(input.streamErrors?.[project]);
  const primaryError = Boolean(input.primaryStreamError && (!input.currentProject || input.currentProject === project));
  const regPending = scopeRegistry && Boolean(input.registryPending);
  const regError = scopeRegistry ? (input.registryError ?? '') : '';
  const regPartial = scopeRegistry && Boolean(input.registryPartial);
  return {
    streamError, primaryError, regPending, regError, regPartial,
    key: JSON.stringify([input.visible, input.currentProject, streamError, primaryError, regPending, regError, regPartial]),
  };
}

export type ActiveWorkspaceSelection = {
  readonly url: string;
  readonly target?: WorkspaceTarget;
};

class WorkspaceSummaryStore {
  private projects: readonly SourceInfo[];
  private registry: RegistryStatus;
  private chats: ReadState<DesignList> = emptyRead;
  private visible: boolean;
  private currentProject: string;
  private sources: Readonly<Record<string, SourceSnapshot>>;
  private streamErrors: Readonly<Record<string, boolean>>;
  private primaryStreamError: boolean;
  private input: WorkspaceInput;
  private model: WorkspaceModel;
  private listeners = new Set<() => void>();
  private unsubscribe?: () => void;
  private finished: Readonly<Record<string, SourceReads>> = emptyFinished;
  private finishedListeners = new Set<() => void>();
  private loadedInput?: WorkspaceInput;
  private loadedFinished?: Readonly<Record<string, SourceReads>>;
  private loadedModel?: WorkspaceModel;
  private finishedScopes = new Map<number, string>();
  private nextScopeId = 1;
  private activeSelections = new Map<number, ActiveWorkspaceSelection>();
  private nextSelectionId = 1;
  private scopeListeners = new Set<() => void>();
  private scopeKey = 'none';
  private savedExpanded: ProjectExpandedMap = readExpandedProjects();
  private initialExpanded: Record<string, boolean> = {};
  private effectiveExpanded: ProjectExpandedMap = this.savedExpanded;
  private expandedListeners = new Set<() => void>();
  private order: WorkspaceOrderSnapshot = { projects: readOrder(PROJECT_ORDER_KEY), goals: {} };
  private orderListeners = new Set<() => void>();
  private chatWidth: number = readChatWidth();
  private chatWidthListeners = new Set<() => void>();

  constructor(private store: ConsoleStore, projects: readonly SourceInfo[], registry: RegistryStatus) {
    this.projects = projects;
    this.registry = registry;
    const state = store.getSnapshot();
    this.visible = state.visible;
    this.currentProject = state.currentProject;
    this.sources = state.sources;
    this.streamErrors = state.streamErrors;
    this.primaryStreamError = state.primaryStreamError;
    this.input = this.buildInput();
    this.model = workspaceModel(this.input);
    this.latchInitialExpanded();
  }
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) {
      this.unsubscribe = this.store.subscribe(this.observe);
      const { expandedChanged } = this.refreshFromStore();
      if (expandedChanged) this.notifyExpanded();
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
    let lastKnown: readonly ProjectPrefix[] = [];
    let lastSource: SourceSnapshot | undefined;
    let lastChatsView: ReturnType<typeof projectChatsView> | undefined;
    let lastMeta = '';
    return () => {
      const input = this.getInput();
      const filtered = input.projects.filter(item => item.id === project);
      const known = input.projects.map(({ id, name, prefix }) => ({ id, name, prefix }));
      const source = input.sources[project];
      const chatsView = reconcile(lastChatsView, projectChatsView(input.chats, project));
      const flags = scopedFlags(input, project, filtered);
      if (!cached || lastMeta !== flags.key || lastChatsView !== chatsView
        || !sameProjects(lastProjects, filtered) || !sameProjectMeta(lastKnown, known) || sourceSliceChanged(lastSource, source)) {
        lastProjects = filtered;
        lastKnown = known;
        lastSource = source;
        lastChatsView = chatsView;
        lastMeta = flags.key;
        cached = {
          projects: filtered, knownProjects: known, sources: source ? { [project]: source } : {}, visible: input.visible,
          chats: input.chats, finished: {}, currentProject: input.currentProject,
          registryPending: flags.regPending, registryError: flags.regError, registryPartial: flags.regPartial,
          streamErrors: flags.streamError ? { [project]: true } : {}, primaryStreamError: flags.primaryError,
        };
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
  setRead(projects: readonly SourceInfo[], chats: ReadState<DesignList>, registry: RegistryStatus) {
    const nextProjects = sameProjects(this.projects, projects) ? this.projects : projects;
    const nextChats = sameRead(this.chats, chats) ? this.chats : chats;
    const sameReg = this.registry.pending === registry.pending && this.registry.error === registry.error && this.registry.partial === registry.partial;
    if (nextProjects === this.projects && nextChats === this.chats && sameReg) return;
    this.projects = nextProjects;
    this.chats = nextChats;
    this.registry = sameReg ? this.registry : registry;
    this.captureStore(this.store.getSnapshot());
    const expandedChanged = this.recompute();
    this.notify();
    if (expandedChanged) this.notifyExpanded();
  }
  subscribeFinished = (listener: () => void) => {
    this.finishedListeners.add(listener);
    return () => { this.finishedListeners.delete(listener); };
  };
  subscribeLoaded = (listener: () => void) => {
    const stopBase = this.subscribe(listener);
    const stopFinished = this.subscribeFinished(listener);
    return () => {
      stopBase();
      stopFinished();
    };
  };
  getLoadedModel = () => {
    const input = this.getInput();
    if (this.loadedModel && this.loadedInput === input && this.loadedFinished === this.finished) {
      return this.loadedModel;
    }
    this.loadedInput = input;
    this.loadedFinished = this.finished;
    this.loadedModel = Object.keys(this.finished).length === 0
      ? this.model
      : workspaceModel({ ...input, finished: this.finished });
    return this.loadedModel;
  };
  subscribeProjectExpanded = (listener: () => void) => {
    this.expandedListeners.add(listener);
    return () => { this.expandedListeners.delete(listener); };
  };
  getProjectExpanded = () => {
    if (!this.unsubscribe) this.refreshFromStore();
    return this.effectiveExpanded;
  };
  expandedIdsFor(input: WorkspaceInput, expanded: ProjectExpandedMap) {
    return expandedProjectIds(input === this.input ? this.model : workspaceModel(input), expanded);
  }
  setProjectExpanded(projectId: string, expanded: boolean) {
    if (Object.prototype.hasOwnProperty.call(this.savedExpanded, projectId)
      && this.savedExpanded[projectId] === expanded
      && Boolean(this.effectiveExpanded[projectId]) === expanded) {
      return;
    }
    this.savedExpanded = { ...this.savedExpanded, [projectId]: expanded };
    this.effectiveExpanded = { ...this.initialExpanded, ...this.savedExpanded };
    writeExpandedProjects(this.savedExpanded);
    this.notifyExpanded();
  }
  subscribeOrder = (listener: () => void) => {
    this.orderListeners.add(listener);
    return () => { this.orderListeners.delete(listener); };
  };
  getOrder = () => this.order;
  setProjectOrder(next: readonly string[]) {
    this.order = { ...this.order, projects: [...next] };
    writeOrder(PROJECT_ORDER_KEY, next);
    this.orderListeners.forEach(listener => listener());
  }
  setGoalOrder(projectId: string, next: readonly string[]) {
    this.order = { ...this.order, goals: { ...this.order.goals, [projectId]: [...next] } };
    writeOrder(goalOrderKey(projectId), next);
    this.orderListeners.forEach(listener => listener());
  }
  subscribeChatWidth = (listener: () => void) => {
    this.chatWidthListeners.add(listener);
    return () => { this.chatWidthListeners.delete(listener); };
  };
  getChatWidth = () => this.chatWidth;
  setChatWidth(width: number) {
    const next = writeChatWidth(width);
    if (next === this.chatWidth) return;
    this.chatWidth = next;
    this.chatWidthListeners.forEach(listener => listener());
  }
  subscribeFinishedScopes = (listener: () => void) => {
    this.scopeListeners.add(listener);
    return () => { this.scopeListeners.delete(listener); };
  };
  getFinishedScopeKey = () => this.scopeKey;
  registerFinishedScope(scope: string) {
    const id = this.nextScopeId++;
    this.finishedScopes.set(id, scope);
    this.updateScopeKey();
    return () => {
      if (!this.finishedScopes.delete(id)) return;
      this.updateScopeKey();
    };
  }
  registerActiveSelection(url: string, target?: WorkspaceTarget) {
    const id = this.nextSelectionId++;
    this.activeSelections.set(id, { url, target });
    return () => { this.activeSelections.delete(id); };
  }
  getActiveSelection(url: string): ActiveWorkspaceSelection | null {
    let matched: ActiveWorkspaceSelection | null = null;
    for (const entry of this.activeSelections.values()) {
      if (entry.url === url) matched = entry;
    }
    return matched;
  }
  setFinished(next: Readonly<Record<string, SourceReads>>) {
    const prevKeys = Object.keys(this.finished);
    const nextKeys = Object.keys(next);
    if (prevKeys.length === nextKeys.length && nextKeys.every(key => sameSourceReads(this.finished[key], next[key]))) {
      return;
    }
    const merged: Record<string, SourceReads> = {};
    for (const key of nextKeys) {
      merged[key] = sameSourceReads(this.finished[key], next[key]) ? this.finished[key] : next[key];
    }
    this.finished = merged;
    this.finishedListeners.forEach(listener => listener());
  }
  selectFinished(project: string): () => Readonly<Record<string, SourceReads>> {
    if (!project) return () => this.finished;
    let lastEntry: SourceReads | undefined;
    let cached: Readonly<Record<string, SourceReads>> = emptyFinished;
    return () => {
      const entry = this.finished[project];
      if (entry !== lastEntry) {
        lastEntry = entry;
        cached = entry ? { [project]: entry } : emptyFinished;
      }
      return cached;
    };
  }
  private updateScopeKey() {
    let next = 'none';
    if (this.finishedScopes.size > 0) {
      const values = [...this.finishedScopes.values()];
      if (values.includes('all')) {
        next = 'all';
      } else {
        const ids = new Set<string>();
        for (const value of values) {
          for (const id of JSON.parse(value) as string[]) ids.add(id);
        }
        next = JSON.stringify([...ids].sort());
      }
    }
    if (next === this.scopeKey) return;
    this.scopeKey = next;
    this.scopeListeners.forEach(listener => listener());
  }
  private storeChanged(state: ConsoleState) {
    if (state.visible !== this.visible || state.currentProject !== this.currentProject
      || state.primaryStreamError !== this.primaryStreamError || state.streamErrors !== this.streamErrors) return true;
    if (state.sources === this.sources) return false;
    return this.projects.some(project => sourceSliceChanged(this.sources[project.id], state.sources[project.id]));
  }
  private captureStore(state: ConsoleState) {
    this.visible = state.visible;
    this.currentProject = state.currentProject;
    this.sources = state.sources;
    this.streamErrors = state.streamErrors;
    this.primaryStreamError = state.primaryStreamError;
  }
  private refreshFromStore() {
    const state = this.store.getSnapshot();
    if (!this.storeChanged(state)) return { changed: false, expandedChanged: false };
    this.captureStore(state);
    const expandedChanged = this.recompute();
    return { changed: true, expandedChanged };
  }
  private observe = () => {
    const { changed, expandedChanged } = this.refreshFromStore();
    if (changed) this.notify();
    if (expandedChanged) this.notifyExpanded();
  };
  private buildInput(): WorkspaceInput {
    return {
      projects: this.projects, sources: this.sources, visible: this.visible, chats: this.chats, finished: {},
      currentProject: this.currentProject, registryPending: this.registry.pending, registryError: this.registry.error,
      registryPartial: this.registry.partial, streamErrors: this.streamErrors, primaryStreamError: this.primaryStreamError,
    };
  }
  private latchInitialExpanded(): boolean {
    let changed = false;
    for (const entry of this.model.coverage) {
      if (!entry.snapshot || Object.prototype.hasOwnProperty.call(this.initialExpanded, entry.project)) continue;
      const initial = projectHasRunningGoal(this.model, entry.project);
      this.initialExpanded[entry.project] = initial;
      if (!Object.prototype.hasOwnProperty.call(this.savedExpanded, entry.project)
        && Boolean(this.effectiveExpanded[entry.project]) !== initial) {
        changed = true;
      }
    }
    if (changed) {
      this.effectiveExpanded = { ...this.initialExpanded, ...this.savedExpanded };
    }
    return changed;
  }
  private recompute(): boolean {
    this.input = this.buildInput();
    this.model = workspaceModel(this.input);
    return this.latchInitialExpanded();
  }
  private notify() { this.listeners.forEach(listener => listener()); }
  private notifyExpanded() { this.expandedListeners.forEach(listener => listener()); }
}

const SummaryContext = createContext<WorkspaceSummaryStore | null>(null);

function SummarySync({ summary, projects, registryPending, registryError, registryPartial }: {
  summary: WorkspaceSummaryStore; projects: readonly SourceInfo[];
  registryPending: boolean; registryError: string; registryPartial: boolean;
}) {
  const composeOwner = useContext(ComposeOwnerContext);
  const ids = useMemo(() => projects.filter(project => !project.error).map(project => project.id), [projects]);
  const currentProject = useDataSelector(state => state.currentProject);
  const visible = useDataSelector(state => state.visible);
  const revision = useDataSelector(state => JSON.stringify(ids.map(id => [id,
    panelRevision(state, id, chatTables), state.sources[id]?.design_choices, state.sources[id]?.inbox])));
  const [sourceOwner, setSourceOwner] = useState(() => ({ current: currentProject, generation: 0 }));
  if (currentProject && currentProject !== sourceOwner.current) {
    setSourceOwner({
      current: currentProject,
      generation: sourceOwner.current ? sourceOwner.generation + 1 : sourceOwner.generation,
    });
  }
  const key = `chats:${sourceOwner.generation}`;
  // /api/design is a global list; it rejects project/filter parameters.
  const reads = useRead<DesignList>(ids.length ? [{ key, path: '/api/design', revision }] : [], visible, mergeDesignList);
  const chats = reads[key] ?? emptyRead;
  useLayoutEffect(() => {
    summary.setRead(projects, chats, { pending: registryPending, error: registryError, partial: registryPartial });
  }, [summary, projects, chats, registryPending, registryError, registryPartial]);
  const chatList = chats.data?.chats;
  useLayoutEffect(() => {
    if (composeOwner && chatList) composeOwner.observeGoalChats(chatList);
  }, [composeOwner, chatList]);
  return null;
}

const emptyIdSet: ReadonlySet<string> = new Set();

function FinishedSync({ summary, projects }: {
  summary: WorkspaceSummaryStore; projects: readonly SourceInfo[];
}) {
  const scopeKey = useSyncExternalStore(
    summary.subscribeFinishedScopes,
    summary.getFinishedScopeKey,
    summary.getFinishedScopeKey,
  );
  const activeIds = useMemo<ReadonlySet<string>>(() => {
    if (scopeKey === 'none') return emptyIdSet;
    if (scopeKey === 'all') return new Set(projects.map(project => project.id));
    return new Set(JSON.parse(scopeKey) as string[]);
  }, [projects, scopeKey]);
  const finished = useWorkspaceFinished(projects, activeIds);
  useLayoutEffect(() => {
    summary.setFinished(finished);
  }, [summary, finished]);
  return null;
}

/** Shell lifetime, not workspace-screen lifetime: auxiliary routes and sidebar share
 * the same summary and finished-Goal reads without repeating requests on route switches. */
export function WorkspaceSummaryProvider({
  projects, registryPending = false, registryError = '', registryPartial = false, children,
}: {
  projects: readonly SourceInfo[]; registryPending?: boolean; registryError?: string; registryPartial?: boolean; children: ReactNode;
}) {
  const store = useConsoleData();
  const [summary] = useState(() => new WorkspaceSummaryStore(store, projects, {
    pending: registryPending, error: registryError, partial: registryPartial,
  }));
  return <SummaryContext value={summary}>
    <SummarySync summary={summary} projects={projects} registryPending={registryPending}
      registryError={registryError} registryPartial={registryPartial} />
    <FinishedSync summary={summary} projects={projects} />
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
export const useOptionalWorkspaceSummaryStore = () => useContext(SummaryContext);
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
/** Read-only all-project summary including already-loaded finished Goals, without starting reads. */
export function useWorkspaceLoadedSummary(enabled = true): WorkspaceModel | null {
  const summary = useContext(SummaryContext);
  const active = enabled && Boolean(summary);
  return useSyncExternalStore(
    active ? summary!.subscribeLoaded : noopSubscribe,
    active ? summary!.getLoadedModel : readNull,
    active ? summary!.getLoadedModel : readNull,
  );
}
export function useWorkspaceProjectExpanded() {
  const summary = useContext(SummaryContext);
  const read = () => (summary ? summary.getProjectExpanded() : emptyExpanded);
  const expanded = useSyncExternalStore(summary ? summary.subscribeProjectExpanded : noopSubscribe, read, read);
  const setExpanded = useCallback((projectId: string, next: boolean) => {
    summary?.setProjectExpanded(projectId, next);
  }, [summary]);
  return { expanded, setExpanded };
}
export function useWorkspaceOrder() {
  const summary = useContext(SummaryContext);
  const [localOrder, setLocalOrder] = useState<WorkspaceOrderSnapshot>(() => ({
    projects: readOrder(PROJECT_ORDER_KEY),
    goals: {},
  }));
  const readLocal = useCallback(() => localOrder, [localOrder]);
  const order = useSyncExternalStore(
    summary ? summary.subscribeOrder : noopSubscribe,
    summary ? summary.getOrder : readLocal,
    summary ? summary.getOrder : readLocal,
  );
  const setProjectOrder = useCallback((next: readonly string[]) => {
    if (summary) {
      summary.setProjectOrder(next);
    } else {
      writeOrder(PROJECT_ORDER_KEY, next);
      setLocalOrder(prev => ({ ...prev, projects: [...next] }));
    }
  }, [summary]);
  const setGoalOrder = useCallback((projectId: string, next: readonly string[]) => {
    if (summary) {
      summary.setGoalOrder(projectId, next);
    } else {
      writeOrder(goalOrderKey(projectId), next);
      setLocalOrder(prev => ({ ...prev, goals: { ...prev.goals, [projectId]: [...next] } }));
    }
  }, [summary]);
  return { order, setProjectOrder, setGoalOrder };
}
export function useWorkspaceChatWidth() {
  const summary = useContext(SummaryContext);
  const [localWidth, setLocalWidth] = useState<number>(() => readChatWidth());
  const readLocal = useCallback(() => localWidth, [localWidth]);
  const width = useSyncExternalStore(
    summary ? summary.subscribeChatWidth : noopSubscribe,
    summary ? summary.getChatWidth : readLocal,
    summary ? summary.getChatWidth : readLocal,
  );
  const setWidth = useCallback((next: number) => {
    if (summary) {
      summary.setChatWidth(next);
    } else {
      setLocalWidth(writeChatWidth(next));
    }
  }, [summary]);
  return { width, setWidth };
}
/** Shared list model with scoped finished-Goal reads owned by WorkspaceSummaryProvider. */
export function useWorkspaceList(project = '', includeAllFinished = false) {
  const summary = useSummaryStore();
  const readInput = useMemo(() => summary.selectInput(project), [summary, project]);
  const readFinished = useMemo(() => summary.selectFinished(project), [summary, project]);
  const input = useSyncExternalStore(summary.subscribe, readInput, readInput);
  const expanded = useSyncExternalStore(
    summary.subscribeProjectExpanded,
    summary.getProjectExpanded,
    summary.getProjectExpanded,
  );
  const scopeKey = useMemo(() => {
    if (project) return JSON.stringify([project]);
    if (includeAllFinished) return 'all';
    return JSON.stringify(summary.expandedIdsFor(input, expanded));
  }, [project, includeAllFinished, summary, input, expanded]);
  useLayoutEffect(() => summary.registerFinishedScope(scopeKey), [summary, scopeKey]);
  const finished = useSyncExternalStore(summary.subscribeFinished, readFinished, readFinished);
  return useMemo(() => workspaceModel({ ...input, project, finished }), [input, project, finished]);
}
