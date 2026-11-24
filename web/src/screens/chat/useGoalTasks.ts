import { useCallback, useState } from 'react';
import { useDataSelector } from '../../data';
import type { Row } from '../../data';
import { mergeRows } from '../../data/merge';
import { useGoalDetail } from '../detail/useTaskDetail';
import type { DetailResult, GoalDetail, TaskRow } from '../detail/useTaskDetail';
import type { Target } from '../workspace/navigation';

const emptyRows: readonly Row[] = [];

export type GoalTasks = { read: DetailResult<GoalDetail>; tasks: readonly TaskRow[]; retry(): void };
/** One Goal read and one Task membership projection, shared by progress and conversation.
 * The source base deliberately omits completed Tasks; a full detail is authoritative. */
export function useGoalTasks(target: Target | undefined, active: boolean): GoalTasks | undefined {
  const goal = target?.kind === 'goal' ? target.goal : '', project = target?.project ?? '';
  const fallback = useDataSelector(useCallback(state => {
    if (!project || !goal) return emptyRows;
    const source = state.sources[project];
    return mergeRows(source?.tasks ?? [], source?.graph_tasks ?? []).filter(row => row.goal === goal);
  }, [project, goal]));
  const [refreshToken, setRefreshToken] = useState(0);
  const read = useGoalDetail({ project, id: goal }, { active: active && !!project && !!goal, refreshToken });
  const retry = () => { if (active && read.error) setRefreshToken(token => token + 1); };
  const rows = read.data?.tasks ?? fallback;
  const tasks = rows.filter(row => row.goal === goal).map(row => ({ ...row, project, goal,
    human_questions: row.human_questions ?? [], pending_inputs: row.pending_inputs ?? [] })) as TaskRow[];
  return target?.kind === 'goal' ? { read, tasks, retry } : undefined;
}
