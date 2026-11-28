import type { AnswerSource } from '../detail/AnswerSource';

export type DecisionRow = {
  readonly seq: string;
  readonly goal: string;
  readonly task: string;
  readonly goal_title: string;
  readonly task_title: string;
  readonly situation: string;
  readonly choice: string;
  readonly verdict: string;
  readonly at: string;
};

export type DecisionHumanAnswer = {
  readonly input_id: string;
  readonly source_turn?: string;
  readonly body: string;
  readonly at: string;
  readonly source?: AnswerSource;
};

export type DecisionHumanQuestion = {
  readonly seq: string;
  readonly body: string;
  readonly at: string;
  readonly chat_id?: string;
  readonly turn_id?: string;
  readonly answers?: readonly DecisionHumanAnswer[];
};

export type DecisionAdvice = {
  readonly run_id: string;
  readonly request_id: string;
  readonly status: string;
  readonly run_status?: string;
  readonly result?: string;
  readonly started_at?: string;
  readonly finished_at?: string;
  readonly instruction?: string;
  readonly human_question?: DecisionHumanQuestion | null;
};

export type DecisionResponse = {
  readonly seq: string;
  readonly run_id: string;
  readonly at: string;
  readonly situation: string;
  readonly choice: string;
  readonly reason: string;
  readonly source_input?: string;
};

export type DecisionQuestion = {
  readonly seq: string;
  readonly run_id: string;
  readonly question: string;
  readonly context: string;
  readonly advice?: readonly DecisionAdvice[];
};

export type DecisionView = DecisionRow & {
  readonly project: string;
  readonly run_id: string;
  readonly parent_run?: string;
  readonly attempt: number;
  readonly round: number;
  readonly lane?: boolean;
  readonly reason: string;
  readonly paths?: readonly string[];
  readonly advice?: readonly DecisionAdvice[];
  readonly response_status: string;
  readonly question_status: string;
  readonly task_chat?: string;
  readonly source_decision?: string;
  readonly source_input?: string;
  readonly responses?: readonly DecisionResponse[];
  readonly questions?: readonly DecisionQuestion[];
};

export type DecisionListResponse = {
  readonly project: string;
  readonly rows: readonly DecisionRow[];
  readonly total: number;
  readonly page: number;
  readonly goal_options?: readonly string[];
};

export type DecisionSortField = 'seq' | 'goal' | 'task' | 'situation' | 'choice' | 'verdict' | 'at';

export type DecisionSortOrder = {
  readonly column: DecisionSortField;
  readonly direction: 'ascending' | 'descending';
};

export const DECISION_PAGE_SIZE = 50;
export const DECISION_TABLES = ['decisions', 'runs', 'advisor_requests', 'advisor_questions', 'human_questions', 'task_inputs', 'design_chats', 'design_turns', 'goals', 'tasks', 'attempt_advice'] as const;
export const DECISION_LIST_TABLES = [...DECISION_TABLES, 'projects'] as const;
export const VERDICT_FILTER_OPTIONS = ['waiting', 'running', 'ok', 'redirect', 'error', 'unrecorded'] as const;
