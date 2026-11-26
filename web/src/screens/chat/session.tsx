import { createContext, useContext, useLayoutEffect, useRef } from 'react';
import { useAddress, useNavigate } from '../../app/navigation';
import { useApi } from '../../data';
import type { ApiClient } from '../../data';
import { href } from '../workspace/navigation';
import type { Target } from '../workspace/navigation';
import type { ChatDetail, ChatRead } from './types';

/** The composer owns the immutable payload/request_id and keeps it on uncertainty.
 * This boundary never retries, clears input, chooses a model or creates a chat on view. */
export type SendInput = { text: string; request_id: string };
export type SendResult = { chat: number; turn: number; status: number };
export type ChatSession = {
  target?: Target; chatId?: number; detail?: ChatDetail; read: ChatRead; active: boolean;
  bindChat?: (target: Target, chatId: number) => void;
  unbindChat?: (target: Target, chatId: number) => void;
  send(input: SendInput): Promise<SendResult>;
};
export const ChatSessionContext = createContext<ChatSession | null>(null);
export function useChatSession() {
  const session = useContext(ChatSessionContext);
  if (!session) throw new Error('ChatPane is required');
  return session;
}
export async function sendMessage(api: ApiClient, target: Target, chat: number | undefined, input: SendInput): Promise<SendResult> {
  if (target.kind === 'notice') throw new Error('Conversation target required');
  const destination = chat ? { chat } : target.kind === 'goal' ? { goal: target.goal }
    : target.kind === 'chat' ? { chat: target.chat } : {};
  return api.post<SendResult>('/design/send', { ...input, ...destination }, { project: target.project });
}
export function useSession(
  target: Target | undefined,
  read: ChatRead,
  active: boolean,
  chatId = read.data?.chat.id,
  bindChat?: (target: Target, chatId: number) => void,
  unbindChat?: (target: Target, chatId: number) => void,
): ChatSession {
  const api = useApi(), address = useAddress(), navigate = useNavigate();
  const owner = JSON.stringify(target), current = useRef(owner);
  useLayoutEffect(() => { current.current = owner; return () => { current.current = ''; }; }, [owner]);
  const resolvedChatId = read.data?.chat.id ?? chatId;
  return { target, chatId: resolvedChatId, read, detail: read.data, active, bindChat, unbindChat, async send(input) {
    if (!target) throw new Error('Conversation target required');
    const reply = await sendMessage(api, target, resolvedChatId, input);
    if (reply.chat > 0) {
      if (target.kind === 'goal') bindChat?.(target, reply.chat);
      // A late acceptance belongs to its original target, never a subsequently opened pane.
      else if (current.current === owner) {
        navigate(href({ kind: 'chat', project: target.project, chat: reply.chat }, address.project));
      }
    }
    return reply;
  } };
}
