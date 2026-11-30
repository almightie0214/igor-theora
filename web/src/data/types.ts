export type Row = { readonly id: string; readonly goal?: string; readonly seq?: number; readonly [key: string]: unknown };
export type EngineState = {
  readonly state?: string; readonly pid?: number; readonly restarting?: boolean; readonly error?: string;
  readonly last_exit?: number; readonly rebuild?: Readonly<Record<string, unknown>>;
  readonly preparing?: { readonly done: number; readonly total: number };
  readonly ui_revision?: string; readonly ui_page?: string; readonly ui_style?: string;
  readonly [key: string]: unknown;
};
export type SourceSnapshot = {
  readonly tasks?: readonly Row[] | null;
  readonly goals?: readonly Row[] | null;
  readonly graph_tasks?: readonly Row[] | null;
  readonly finished?: { readonly rev: string; readonly goals: number; readonly done?: number; readonly total?: number };
  readonly project?: { readonly id?: string; readonly name?: string; readonly [key: string]: unknown };
  readonly engine?: EngineState;
  readonly execution?: Readonly<Record<string, unknown>>;
  readonly [key: string]: unknown;
};
export type BaseMessage = { sources: readonly { project: string; current?: boolean; snapshot: SourceSnapshot; after: number }[] };
export type RowsMessage = SourceSnapshot & { source: string; removed?: Partial<Record<'tasks' | 'goals' | 'graph_tasks', readonly Row[]>> };
export type TablesMessage = { project: string; tables: readonly string[] };
export type TaskRef = { project: string; goal: string; task: string };
export type DesignLogRef = { project: string; design: true; run: number };
export type LogEvent = { readonly seq: number; readonly [key: string]: unknown };
export type LogRun = {
  readonly run: number; readonly events: readonly LogEvent[];
  readonly gates?: readonly LogRun[]; readonly [key: string]: unknown;
};
export type LogMessage =
  | (TaskRef & { design?: false; runs: readonly LogRun[]; after: number })
  | { project: string; design: true; runs: readonly LogRun[]; after: number };
export const taskKey = (ref: TaskRef) => JSON.stringify([ref.project, ref.goal, ref.task]);
export type LogRef = (TaskRef & { design?: false; run?: number }) | DesignLogRef;
export const logTargetKey = (ref: { project: string; design?: boolean; goal?: string; task?: string }) =>
  ref.design ? JSON.stringify([ref.project, 'design']) : JSON.stringify([ref.project, ref.goal ?? '', ref.task ?? '']);
export const logKey = (ref: LogRef) =>
  ref.design ? JSON.stringify([ref.project, 'design', ref.run]) : JSON.stringify([ref.project, ref.goal, ref.task, ref.run ?? null]);
