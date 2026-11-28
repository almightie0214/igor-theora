import { useDataSelector, usePanelRevision } from '../../data';
import { useRead } from './useRead';
import { unread } from './types';
import type { ChatSummary, ReadState } from './types';

export type Draft = { id: string; title?: string; revision: number; ready: boolean; goal_id?: string; body?: { summary?: string; design?: string; tasks?: readonly { id?: string; title: string; spec?: string }[] } };
export type Turn = { id: number; task_question_seq?: number; task_answer_input?: number; answer?: string; task?: string;
  choice_closed_at?: string; decision?: { questions: readonly { title: string; options: readonly { id: string; label: string }[] }[] } };
export type DesignDetail = { chat: ChatSummary; turns: readonly Turn[]; drafts: readonly Draft[] };
const chatTables = ['design_chats', 'design_turns', 'design_drafts', 'design_attachments', 'task_inputs', 'human_questions', 'runs', 'events', 'usage', 'goals', 'tasks'];
export function useChatDetail(project: string, chat: number | undefined, active: boolean): ReadState<DesignDetail> {
  const visible = useDataSelector(state => state.visible), revision = usePanelRevision(project, chatTables);
  const key = chat ? String(chat) : '';
  const reads = useRead<DesignDetail>(key ? [{ key, project, path: `/api/design/${key}`, revision }] : [], visible && active);
  return reads[key] ?? unread<DesignDetail>();
}
