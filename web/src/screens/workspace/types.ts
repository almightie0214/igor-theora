import type { ErrorKind, Row, SourceSnapshot } from '../../data';
import type { ProjectPrefix } from '../board/model';

/** One bounded read. `fresh` is false until a reply for the current inputs arrived. */
export type ReadState<T> = {
  phase: 'unread' | 'loading' | 'ready' | 'refreshing' | 'error' | 'stale';
  data?: T;
  error?: string;
  errorKind?: ErrorKind;
  fresh: boolean;
  confirmed?: boolean;
};
export function readConfirmed<T>(read?: ReadState<T>): boolean {
  if (!read || read.phase === 'error' || read.error) return false;
  return read.confirmed ?? read.data !== undefined;
}
export function sameRead<T>(a: ReadState<T>, b: ReadState<T>): boolean {
  return a === b || (a.phase === b.phase && a.fresh === b.fresh && a.confirmed === b.confirmed
    && a.error === b.error && a.errorKind === b.errorKind && a.data === b.data);
}
export type ReadQuery = { key: string; path: string; project?: string; revision: string; active?: boolean };
/** /api/design list row: the summary the list, badge and conversation tab share. */
export type ChatSummary = {
  id: number; project: string; title: string; goal?: string; goal_seq?: number; goal_title?: string;
  has_draft?: boolean; asks?: number; pending_choice?: number; preview?: string; preview_mine?: boolean;
  pending?: boolean; running?: boolean; error?: string; unread_answers?: number; unread_errors?: number;
  updated_at?: string;
};
export type SourceInfo = { id: string; name?: string; prefix?: string; error?: string };
export type DesignList = { chats: ChatSummary[]; projects: SourceInfo[]; partial?: boolean; registry_error?: string };
export type FinishedHeads = { goals: readonly Row[] };
export type HistoryGroup = {
  project: string; goal: string; activity_at?: string; completed_at?: string;
};
export type HistoryPage = {
  groups: readonly HistoryGroup[]; page: number; total: number;
  projects: SourceInfo[]; partial?: boolean; registry_error?: string;
};
export type InboxItem = {
  kind: string; key?: string; id?: string; goal?: string; draft?: string; chat?: number; title?: string;
  [key: string]: unknown;
};
export type WorkspaceTarget = { project: string } & (
  { kind: 'goal'; goal: string } | { kind: 'chat'; chat: number } | { kind: 'notice'; notice: string }
);
export type WorkspaceItem = {
  key: string; target: WorkspaceTarget; title: string; seq?: number; goal?: Row; chat?: ChatSummary;
  status?: string; progress?: { done: number; total: number }; fresh: boolean;
  reasons: readonly string[]; notices: readonly InboxItem[];
  activityAt?: string; completedAt?: string;
};
export type SourceReads = {
  heads: ReadState<FinishedHeads>; history: ReadState<HistoryPage>;
};
export type WorkspaceInput = {
  projects: readonly SourceInfo[]; sources: Readonly<Record<string, SourceSnapshot>>;
  knownProjects?: readonly ProjectPrefix[];
  chats: ReadState<DesignList>; finished: Readonly<Record<string, SourceReads>>;
  visible: boolean; project?: string;
  currentProject?: string;
  registryPending?: boolean;
  registryError?: string;
  registryPartial?: boolean;
  streamErrors?: Readonly<Record<string, boolean>>;
  primaryStreamError?: boolean;
};
export type WorkspaceModel = {
  chats: ReadState<DesignList>;
  items: WorkspaceItem[];
  attention: WorkspaceItem[]; active: WorkspaceItem[]; designing: WorkspaceItem[];
  recent: WorkspaceItem[]; unknownRecent: WorkspaceItem[]; unresolved: WorkspaceItem[];
  /** Goal chats whose Goal left the read live snapshot (ended); the side list does not draw them. */
  endedUnread: WorkspaceItem[];
  attentionCount: number; attentionComplete: boolean;
  loading: boolean; failed: boolean; failureDetail: string;
  projects: readonly ProjectPrefix[];
  coverage: { project: string; snapshot: boolean; chats: boolean; error?: string; finished?: SourceReads; finishedGoals?: number }[];
  history: { href: string; ranges: { project: string; page?: number; total?: number; hasMore?: boolean; fresh: boolean }[] };
};
export const unread = <T,>(): ReadState<T> => ({ phase: 'unread', fresh: false });
export const targetKey = (target: WorkspaceTarget) => JSON.stringify(target.kind === 'goal'
  ? [target.project, 'goal', target.goal] : target.kind === 'chat'
    ? [target.project, 'chat', target.chat] : [target.project, 'notice', target.notice]);
