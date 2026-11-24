import { useState } from 'react';
import { t } from '../../app/language';
import { ApiError, useApi, useDataSelector, usePanelRevision, useRoundRead } from '../../data';
import type { ApiClient, RoundState } from '../../data';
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

type ListResult = {
  readonly rows: readonly DecisionRow[];
  readonly total: number;
  readonly goals: readonly string[];
  readonly settledKey: string;
  readonly settledRevision: string;
};

class ListFailure extends Error {
  constructor(message: string, readonly key: string, readonly revision: string) {
    super(message);
  }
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

async function readDecisionList(
  api: ApiClient,
  project: string,
  key: string,
  revision: string,
  signal: AbortSignal,
): Promise<ListResult> {
  try {
    const response = await api.get<DecisionListResponse>(`/api/decisions?${key}`, { signal });
    if (response.project !== project) throw new Error(t('결정 출처가 일치하지 않습니다.'));
    return {
      rows: response.rows,
      total: response.total,
      goals: response.goal_options ?? [],
      settledKey: key,
      settledRevision: revision,
    };
  } catch (failure) {
    if (failure instanceof ApiError && failure.kind === 'cancelled') throw failure;
    throw new ListFailure(failure instanceof Error ? failure.message : String(failure), key, revision);
  }
}

function toListState(read: RoundState<ListResult>, fallbackGoals: readonly string[]): DecisionListState {
  const data = read.data;
  const failed = read.error instanceof ListFailure ? read.error : undefined;
  return {
    rows: data ? data.rows : null,
    total: data ? data.total : 0,
    goals: data ? data.goals : fallbackGoals,
    busy: read.running,
    error: read.error ? read.error.message : '',
    at: read.updatedAt ? new Date(read.updatedAt).toISOString() : '',
    settledKey: failed ? failed.key : (data ? data.settledKey : ''),
    settledRevision: failed ? failed.revision : (data ? data.settledRevision : ''),
  };
}

export function useDecisionList(query: DecisionListQuery) {
  const api = useApi();
  const visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(query.project, DECISION_LIST_TABLES);
  const [refreshToken, setRefreshToken] = useState(0);
  const { project, search, page, goal, verdict } = query;
  const currentKey = buildQuery({ project, search, page, goal, verdict }).toString();

  const read = useRoundRead<ListResult>({
    target: project ? currentKey : '',
    signal: revision,
    visible,
    refresh: refreshToken,
    run: signal => readDecisionList(api, project, currentKey, revision, signal),
  });

  const [lastGoals, setLastGoals] = useState<{ project: string; goals: readonly string[] }>({ project, goals: [] });
  const nextGoals = read.data?.goals ?? (lastGoals.project === project ? lastGoals.goals : []);
  if (lastGoals.project !== project || lastGoals.goals !== nextGoals) {
    setLastGoals({ project, goals: nextGoals });
  }

  const state = toListState(read, nextGoals);
  const settled = !project || (state.settledKey === currentKey && state.settledRevision === revision);

  return {
    state,
    visible,
    settled,
    refresh: () => setRefreshToken(count => count + 1),
  };
}
