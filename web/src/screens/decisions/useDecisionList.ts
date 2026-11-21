import { useEffect, useMemo, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { ApiError, useConsoleData, useDataSelector, usePanelRevision } from '../../data';
import type { ConsoleStore } from '../../data';
import { DECISION_LIST_TABLES } from './types';
import type { DecisionListResponse, DecisionRow } from './types';

export type DecisionListState = {
  readonly rows: readonly DecisionRow[] | null;
  readonly total: number;
  readonly goals: readonly string[];
  readonly busy: boolean;
  readonly error: string;
  readonly at: string;
  readonly settledKey: string;
  readonly settledRevision: string;
};

export type DecisionListQuery = {
  readonly project: string;
  readonly search: string;
  readonly page: number;
  readonly goal: string;
  readonly verdict: string;
};

function isCancelled(error: unknown): boolean {
  return error instanceof ApiError && error.kind === 'cancelled';
}

function buildQuery(query: DecisionListQuery): URLSearchParams {
  const params = new URLSearchParams({
    project: query.project,
    q: query.search,
    page: String(query.page),
  });
  if (query.goal) params.set('goal', query.goal);
  if (query.verdict) params.set('verdict', query.verdict);
  return params;
}

export class DecisionListReader {
  private state: DecisionListState = {
    rows: null, total: 0, goals: [], busy: false, error: '', at: '',
    settledKey: '', settledRevision: '',
  };
  private listeners = new Set<() => void>();
  private key = '';
  private query: DecisionListQuery;
  private dirty = true;
  private serial = 0;
  private active = false;
  private attached = false;
  private lastRevision?: string;
  private controller: AbortController | null = null;
  private running: Promise<void> | null = null;

  constructor(private store: ConsoleStore, initial: DecisionListQuery) {
    this.query = initial;
    this.key = buildQuery(initial).toString();
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };

  getSnapshot = () => this.state;

  private publish(next: Partial<DecisionListState>) {
    this.state = { ...this.state, ...next };
    this.listeners.forEach(listener => listener());
  }

  attach() {
    this.attached = true;
    if (this.active && this.dirty && this.query.project) this.start();
  }

  detach() {
    this.attached = false;
    if (this.controller) {
      this.dirty = true;
      this.controller.abort();
      this.controller = null;
    }
  }

  sync(query: DecisionListQuery, active: boolean, revision: string) {
    this.active = active;
    const nextKey = buildQuery(query).toString();
    this.query = query;
    if (nextKey !== this.key) {
      this.key = nextKey;
      this.serial++;
      this.dirty = true;
      this.controller?.abort();
      this.publish({ rows: null, total: 0, error: '', at: '', settledKey: '', settledRevision: '' });
    }
    if (this.lastRevision === undefined) {
      this.lastRevision = revision;
    } else if (this.lastRevision !== revision) {
      this.lastRevision = revision;
      this.dirty = true;
    }
    if (!this.active) {
      if (this.controller) {
        this.dirty = true;
        this.controller.abort();
      }
      return;
    }
    if (this.attached && this.dirty && this.query.project) this.start();
  }

  refresh() {
    if (!this.attached) return;
    this.serial++;
    this.dirty = true;
    this.controller?.abort();
    if (this.active && this.query.project) this.start();
  }

  private start() {
    if (this.running || !this.attached || !this.active || !this.dirty || !this.query.project) return;
    this.publish({ busy: true });
    this.running = this.rounds().finally(() => {
      this.running = null;
      if (!this.attached) {
        if (this.state.busy) this.publish({ busy: false });
        return;
      }
      this.publish({ busy: false });
      if (this.active && this.dirty && this.query.project) this.start();
    });
  }

  private async rounds() {
    do {
      this.dirty = false;
      await this.readOnce();
    } while (this.attached && this.dirty && this.active && Boolean(this.query.project));
  }

  private superseded(serial: number, key: string): boolean {
    return serial !== this.serial || key !== this.key;
  }

  private detached(controller: AbortController, failure?: unknown): boolean {
    return !this.attached || controller.signal.aborted || (failure !== undefined && isCancelled(failure));
  }

  private async readOnce() {
    const serial = this.serial;
    const key = this.key;
    const revision = this.lastRevision ?? '';
    const project = this.query.project;
    const controller = new AbortController();
    this.controller = controller;
    try {
      const response = await this.store.api.get<DecisionListResponse>(
        `/api/decisions?${key}`,
        { signal: controller.signal },
      );
      if (this.superseded(serial, key)) return;
      if (this.detached(controller)) { this.dirty = true; return; }
      if (response.project !== project) throw new Error(t('결정 출처가 일치하지 않습니다.'));
      this.publish({
        rows: response.rows,
        total: response.total,
        goals: response.goal_options ?? [],
        error: '',
        at: new Date().toISOString(),
        settledKey: key,
        settledRevision: revision,
      });
    } catch (failure) {
      if (this.superseded(serial, key)) return;
      if (this.detached(controller, failure)) { this.dirty = true; return; }
      this.publish({
        error: failure instanceof Error ? failure.message : String(failure),
        settledKey: key,
        settledRevision: revision,
      });
    } finally {
      if (this.controller === controller) this.controller = null;
    }
  }
}

export function useDecisionList(query: DecisionListQuery) {
  const store = useConsoleData();
  const visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(query.project, DECISION_LIST_TABLES);
  const { project, search, page, goal, verdict } = query;
  const reader = useMemo(
    () => new DecisionListReader(store, { project, search, page, goal, verdict }),
    // Re-create reader only when store or project changes; filter/page changes flow through sync().
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [store, project],
  );
  const state = useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);

  useEffect(() => {
    reader.attach();
    return () => reader.detach();
  }, [reader]);
  useEffect(() => {
    reader.sync({ project, search, page, goal, verdict }, visible, revision);
  }, [reader, project, search, page, goal, verdict, visible, revision]);

  const currentKey = buildQuery({ project, search, page, goal, verdict }).toString();
  const settled = !project || (state.settledKey === currentKey && state.settledRevision === revision);

  return {
    state,
    visible,
    settled,
    refresh: () => reader.refresh(),
  };
}
