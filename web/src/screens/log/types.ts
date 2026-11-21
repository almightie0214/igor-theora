import type { LogEvent, LogRun } from '../../data';

export type Event = LogEvent & {
  at?: string; kind?: string; label?: string; text?: string; tone?: string; result?: string;
  more?: boolean; call?: string; path?: string; added?: number; removed?: number;
  model?: string; effort?: string; calls?: number; message?: string; usage?: string; usage_title?: string;
  refresh?: boolean; served?: readonly string[]; requested_model?: string;
  inputs?: readonly { id: number; kind: string; question?: number }[];
};
export type Run = LogRun & { header?: string; model?: string; open?: boolean; events: readonly Event[]; gates?: readonly Run[] };
export type EventBody = { text?: string; format?: string; diff_lines?: boolean; diff?: { path: string; old: string; new: string } };
export type EventRow = {
  key: string; event: Event; result?: Event; seq: number; more: boolean; usage: string; usageTitle: string;
};
export type CommentaryRow = { key: string; commentary: string; truncated: boolean };
export type Item = EventRow | CommentaryRow;
export type RunView = { run: number; header: string; model: string; effort: string; open: boolean; items: readonly Item[]; gates: readonly RunView[] };
