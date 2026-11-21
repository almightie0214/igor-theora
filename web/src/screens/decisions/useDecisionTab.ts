import { useEffect, useMemo, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { ApiError, useConsoleData, usePanelRevision } from '../../data';
import type { ConsoleStore } from '../../data';
import type { DetailTaskRef } from '../detail/tabs';
import { isPositiveSeq } from './model';
import { DECISION_TABLES } from './types';
import type { DecisionListResponse, DecisionRow, DecisionView } from './types';

export type DecisionTabState = {
  readonly page: number;
  readonly rows: readonly DecisionRow[] | null;
  readonly total: number;
  readonly open: ReadonlySet<string>;
  readonly items: ReadonlyMap<string, DecisionView | null>;
  readonly busy: boolean;
  readonly error: string;
  readonly at: string;
};

type TabLifecycle = {
  active: boolean;
  revision: string;
  targetSeq: string;
};

function isCancelled(error: unknown): boolean {
  return error instanceof ApiError && error.kind === 'cancelled';
}

export class DecisionTabReader {
  private state: DecisionTabState;
  private listeners = new Set<() => void>();
  private dirty = true;
  private fullWanted = 1;
  private fullSettled = 0;
  private serial = 0;
  private active = false;
  private attached = false;
  private targetSeq: string;
  private lastRevision?: string;
  private controller: AbortController | null = null;
  private running: Promise<void> | null = null;

  constructor(
    private store: ConsoleStore,
    private ref: DetailTaskRef,
    initialSeq: string,
  ) {
    this.targetSeq = initialSeq;
    const open = new Set<string>();
    if (isPositiveSeq(initialSeq)) open.add(initialSeq);
    this.state = { page: 1, rows: null, total: 0, open, items: new Map(), busy: false, error: '', at: '' };
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };

  getSnapshot = () => this.state;

  private publish(next: Partial<DecisionTabState>) {
    this.state = { ...this.state, ...next };
    this.listeners.forEach(listener => listener());
  }

  attach() {
    this.attached = true;
    if (this.active && this.dirty) this.start();
  }

  detach() {
    this.attached = false;
    if (this.controller) {
      this.dirty = true;
      this.controller.abort();
      this.controller = null;
    }
  }

  sync({ active, revision, targetSeq }: TabLifecycle) {
    this.active = active;
    if (this.lastRevision === undefined) {
      this.lastRevision = revision;
    } else if (this.lastRevision !== revision) {
      this.lastRevision = revision;
      this.dirty = true;
      this.fullWanted++;
    }
    if (targetSeq !== this.targetSeq) {
      this.applyTargetSeq(targetSeq);
    }
    if (this.attached && this.active && this.dirty) this.start();
  }

  private applyTargetSeq(seq: string) {
    const previous = this.targetSeq;
    this.targetSeq = seq;
    if (!isPositiveSeq(seq)) return;
    const open = seq === previous ? new Set(this.state.open) : new Set<string>();
    open.add(seq);
    this.publish({ open });
    this.bump(true);
  }

  toggle(seq: string) {
    if (!this.attached) return;
    const open = new Set(this.state.open);
    if (open.has(seq)) open.delete(seq);
    else open.add(seq);
    this.publish({ open });
    this.bump(false);
  }

  setPage(page: number) {
    if (!this.attached || page < 1 || page === this.state.page) return;
    this.publish({ page, rows: null, error: '' });
    this.bump(false);
  }

  refresh() {
    if (!this.attached) return;
    this.bump(true);
  }

  private bump(full: boolean) {
    this.serial++;
    this.dirty = true;
    if (full) this.fullWanted++;
    this.controller?.abort();
    if (this.attached && this.active) this.start();
  }

  private start() {
    if (this.running || !this.attached || !this.active || !this.dirty) return;
    this.publish({ busy: true });
    this.running = this.rounds().finally(() => {
      this.running = null;
      if (!this.attached) {
        if (this.state.busy) this.publish({ busy: false });
        return;
      }
      this.publish({ busy: false });
      if (this.active && this.dirty) this.start();
    });
  }

  private async rounds() {
    do {
      this.dirty = false;
      await this.readRound();
    } while (this.attached && this.dirty && this.active);
  }

  private collectItems(full: boolean) {
    const items = new Map(this.state.items);
    if (full) {
      for (const seq of items.keys()) {
        if (!this.state.open.has(seq)) items.delete(seq);
      }
    }
    const seqs = [...this.state.open].filter(seq => full || !items.has(seq));
    return { items, seqs };
  }

  private fetchRound(full: boolean, seqs: readonly string[], signal: AbortSignal) {
    const { project, goal, task } = this.ref;
    const query = new URLSearchParams({ project, goal, task, page: String(this.state.page) });
    const pageRead: Promise<DecisionListResponse> = full || !this.state.rows
      ? this.store.api.get<DecisionListResponse>(`/api/decisions?${query}`, { signal })
      : Promise.resolve({ project, rows: this.state.rows, total: this.state.total, page: this.state.page });
    return Promise.all([
      pageRead,
      ...seqs.map(seq => this.store.api.get<DecisionView>(`/api/decision/${encodeURIComponent(seq)}`, { project, signal })),
    ]);
  }

  private async readRound() {
    const serial = this.serial;
    const targetFull = this.fullWanted;
    const full = targetFull > this.fullSettled;
    const { items, seqs } = this.collectItems(full);
    if (!full && this.state.rows && seqs.length === 0) return;

    const controller = new AbortController();
    this.controller = controller;
    const { project, goal, task } = this.ref;
    try {
      const [page, ...loaded] = await this.fetchRound(full, seqs, controller.signal);
      if (serial !== this.serial) return;
      if (!this.attached || controller.signal.aborted) { this.dirty = true; return; }
      if (page.project !== project) throw new Error(t('다른 Task의 결정입니다.'));
      seqs.forEach((seq, index) => {
        const item = loaded[index];
        items.set(seq, item.project === project && item.goal === goal && item.task === task ? item : null);
      });
      this.fullSettled = Math.max(this.fullSettled, targetFull);
      this.publish({ rows: page.rows, total: page.total, items, error: '', at: new Date().toISOString() });
    } catch (failure) {
      if (serial !== this.serial) return;
      if (!this.attached || controller.signal.aborted || isCancelled(failure)) { this.dirty = true; return; }
      this.fullSettled = Math.max(this.fullSettled, targetFull);
      this.publish({ error: failure instanceof Error ? failure.message : String(failure) });
    } finally {
      if (this.controller === controller) this.controller = null;
    }
  }
}

export function useDecisionTab(
  ref: DetailTaskRef,
  options: { active: boolean; targetSeq: string },
) {
  const store = useConsoleData();
  const revision = usePanelRevision(ref.project, DECISION_TABLES);
  const { project, goal, task } = ref;
  const reader = useMemo(
    () => new DecisionTabReader(store, { project, goal, task }, options.targetSeq),
    // Initial targetSeq seeds the reader on new target; updates flow through sync().
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [store, project, goal, task],
  );
  const state = useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);

  useEffect(() => {
    reader.attach();
    return () => reader.detach();
  }, [reader]);
  useEffect(() => {
    reader.sync({ active: options.active, revision, targetSeq: options.targetSeq });
  }, [reader, options.active, revision, options.targetSeq]);

  return {
    state,
    toggle: (seq: string) => reader.toggle(seq),
    setPage: (page: number) => reader.setPage(page),
    refresh: () => reader.refresh(),
  };
}
