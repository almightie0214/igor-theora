import type { Chat } from '../types';

export type DraftTask = {
  readonly id?: string;
  readonly title: string;
  readonly deps?: readonly string[];
  readonly touches?: readonly string[];
  readonly spec?: string;
};

export type DraftBody = {
  readonly summary?: string;
  readonly design?: string;
  readonly tasks?: readonly DraftTask[];
  readonly [key: string]: unknown;
};

export type ContentsDraft = {
  readonly id: string;
  readonly title?: string;
  readonly revision: number;
  readonly ready: boolean;
  readonly goal_id?: string;
  readonly body?: DraftBody;
};

export type ContentsChat = Chat & {
  readonly mode?: string;
  readonly folders?: readonly string[];
  readonly delete_reason?: string;
  readonly running?: boolean;
  readonly uncached?: number;
  readonly cached?: number;
  readonly output?: number;
};

export type ContentsDetail = {
  readonly chat: ContentsChat;
  readonly drafts?: readonly ContentsDraft[];
};

export type ChatActionKind = 'scope' | 'compact' | 'reset' | 'delete';
export type DialogActionKind = Exclude<ChatActionKind, 'compact'>;

export type ChatWarning = {
  readonly folder: string;
  readonly operation: string;
  readonly error: string;
};

export type ChatChangeResult = {
  readonly chat?: number;
  readonly turn?: number;
  readonly warnings?: readonly ChatWarning[];
  readonly status: number;
  readonly error?: string;
};

export type DraftTabId = 'design' | 'tasks' | 'json';

export type PendingChatAction = {
  readonly id: number;
  readonly kind: DialogActionKind;
  readonly chat: ContentsChat;
  readonly source: string;
};
