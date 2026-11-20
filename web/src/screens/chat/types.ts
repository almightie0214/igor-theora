import type { ChatSummary, ReadState } from '../workspace/types';
import type { DesignDetail } from '../workspace/details';
import type { ChatTurn } from '../chat-files/types';

export type Turn = ChatTurn & {
  run_id?: number; created_at?: string; answered_at?: string; stopping?: boolean;
  task_question_seq?: number; task_answer_input?: number; task?: string;
};
export type Chat = ChatSummary & { stopping?: boolean };
export type ChatDetail = Omit<DesignDetail, 'chat' | 'turns'> & { chat: Chat; turns: readonly Turn[] };
export type ChatRead = ReadState<ChatDetail>;
export type StreamIdentity = { project: string; chat: number; turn: number; run: number };
export type StreamItem = {
  request: number; attempt: number; kind: string; item: number; text: string; truncated?: boolean;
};
export type StreamEvent = StreamItem & { seq: number; op: string };
export type StreamState = { seq: number; items: readonly StreamItem[]; status: string; done: boolean };
export const pendingTurn = (turn: Turn) => !turn.answer && !turn.error && !['queued', 'steer', 'cancelled'].includes(turn.delivery ?? '');
export function runningTurn(detail?: ChatDetail) {
  return detail?.chat.stopping ? undefined : detail?.turns.find(turn => turn.delivery === 'running' && turn.run_id && pendingTurn(turn) && !turn.stopping);
}
