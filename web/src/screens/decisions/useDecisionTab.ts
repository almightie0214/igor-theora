import { useEffect, useState, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { RoundReader, useApi, usePanelRevision } from '../../data';
import type { ApiClient, RoundState } from '../../data';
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

type TabData = {
  readonly page: number;
  readonly rows: readonly DecisionRow[];
  readonly total: number;
  readonly items: ReadonlyMap<string, DecisionView | null>;
  readonly at: string;
  readonly settledDemand: string;
};

type TabView = {
  readonly refKey: string;
  readonly page: number;
  readonly open: ReadonlySet<string>;
  readonly targetSeq: string;
  readonly seqEpoch: number;
};

const emptyItems: ReadonlyMap<string, DecisionView | null> = new Map();

function initialView(refKey: string, targetSeq: string): TabView {
  const open = new Set<string>();
  if (isPositiveSeq(targetSeq)) open.add(targetSeq);
  return { refKey, page: 1, open, targetSeq, seqEpoch: 0 };
}

function syncTabView(view: TabView, refKey: string, targetSeq: string): TabView {
  if (view.refKey !== refKey) return initialView(refKey, targetSeq);
  if (view.targetSeq === targetSeq) return view;
  const open = isPositiveSeq(targetSeq) ? new Set([targetSeq]) : view.open;
  const seqEpoch = isPositiveSeq(targetSeq) ? view.seqEpoch + 1 : view.seqEpoch;
  return { ...view, open, targetSeq, seqEpoch };
}

function toTabState(current: TabView, read: RoundState<TabData>, baseline?: TabData): DecisionTabState {
  const data = read.data ?? baseline;
  return {
    page: current.page,
    rows: data && data.page === current.page ? data.rows : null,
    total: data?.total ?? 0,
    open: current.open,
    items: data?.items ?? emptyItems,
    busy: read.running,
    error: read.error?.message ?? '',
    at: data?.at ?? '',
  };
}

async function readTabRound(
  api: ApiClient,
  ref: DetailTaskRef,
  page: number,
  open: ReadonlySet<string>,
  demand: string,
  base: TabData | undefined,
  signal: AbortSignal,
): Promise<TabData> {
  const full = demand !== base?.settledDemand;
  const hasPage = !full && base?.page === page;
  const items = new Map(base?.items);
  if (full) {
    for (const seq of items.keys()) {
      if (!open.has(seq)) items.delete(seq);
    }
  }
  const seqs = [...open].filter(seq => full || !items.has(seq));
  if (hasPage && seqs.length === 0) return { ...base, items };

  const { project, goal, task } = ref;
  const query = new URLSearchParams({ project, goal, task, page: String(page) });
  const pageRead: Promise<DecisionListResponse> = hasPage
    ? Promise.resolve({ project, rows: base.rows, total: base.total, page })
    : api.get<DecisionListResponse>(`/api/decisions?${query}`, { signal });
  const [list, ...loaded] = await Promise.all([
    pageRead,
    ...seqs.map(seq => api.get<DecisionView>(`/api/decision/${encodeURIComponent(seq)}`, { project, signal })),
  ]);
  if (list.project !== project) throw new Error(t('다른 Task의 결정입니다.'));
  seqs.forEach((seq, index) => {
    const item = loaded[index];
    items.set(seq, item.project === project && item.goal === goal && item.task === task ? item : null);
  });
  return {
    page,
    rows: list.rows,
    total: list.total,
    items,
    at: new Date().toISOString(),
    settledDemand: demand,
  };
}

export function useDecisionTab(
  ref: DetailTaskRef,
  options: { active: boolean; targetSeq: string },
) {
  const api = useApi();
  const { project, goal, task } = ref;
  const revision = usePanelRevision(project, DECISION_TABLES);
  const refKey = JSON.stringify([project, goal, task]);
  const [view, setView] = useState(() => initialView(refKey, options.targetSeq));
  const [refreshToken, setRefreshToken] = useState(0);
  const [preserved, setPreserved] = useState<{ refKey: string; data?: TabData }>({ refKey });
  const [reader] = useState(() => new RoundReader<TabData>());

  const current = syncTabView(view, refKey, options.targetSeq);
  if (current !== view) {
    setView(current);
    if (view.refKey !== refKey) setRefreshToken(0);
  }

  const openList = [...current.open].sort();
  const target = JSON.stringify([project, goal, task, current.page, openList, current.seqEpoch]);
  const demand = JSON.stringify([revision, refreshToken, current.seqEpoch]);

  useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);
  const read = reader.project(target, revision, refreshToken);

  const baseline = read.data ?? (preserved.refKey === refKey ? preserved.data : undefined);
  if (preserved.refKey !== refKey || preserved.data !== baseline) {
    setPreserved({ refKey, data: baseline });
  }

  useEffect(() => {
    reader.sync({
      target,
      signal: revision,
      visible: options.active,
      refresh: refreshToken,
      run: (signal, previous) => readTabRound(
        api, { project, goal, task }, current.page, current.open, demand, previous ?? baseline, signal,
      ),
    });
  }, [reader, api, project, goal, task, target, revision, options.active, refreshToken, current.page, current.open, demand, baseline]);

  useEffect(() => () => reader.pause(), [reader]);

  return {
    state: toTabState(current, read, baseline),
    toggle: (seq: string) => setView(prev => {
      const open = new Set(prev.open);
      if (open.has(seq)) open.delete(seq);
      else open.add(seq);
      return { ...prev, open };
    }),
    setPage: (page: number) => setView(prev => (page < 1 || page === prev.page ? prev : { ...prev, page })),
    refresh: () => setRefreshToken(count => count + 1),
  };
}
