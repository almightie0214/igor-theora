import { t } from '../../../app/language';
import type { ApiClient } from '../../../data';
import { useToasts } from '../../../parts/surfaces';
import type { ToastStore } from '../../../parts/surfaces';
import { formatTurnTokens } from '../turns/format';
import { goalLabel } from '../../board/model';
import type { ProjectPrefix } from '../../board/model';
import type {
  ChatActionKind, ChatChangeResult, ChatWarning, ContentsChat, ContentsDraft, DraftBody,
} from './types';

export function chatDeleteReason(chat?: Pick<ContentsChat, 'delete_reason' | 'running'>): string {
  if (chat?.delete_reason) return chat.delete_reason;
  if (chat?.running) return t('작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.');
  return '';
}

export function activeDrafts(drafts?: readonly ContentsDraft[]): ContentsDraft[] {
  return (drafts ?? []).filter(draft => !draft.goal_id || draft.ready);
}

export function registeredDraftGoals(drafts?: readonly ContentsDraft[]): string[] {
  const seen = new Set<string>();
  const goals: string[] = [];
  for (const draft of drafts ?? []) {
    if (!draft.goal_id || seen.has(draft.goal_id)) continue;
    seen.add(draft.goal_id);
    goals.push(draft.goal_id);
  }
  return goals;
}

export function resolveSelectedDraft(drafts: readonly ContentsDraft[], selectedId: string): ContentsDraft | undefined {
  return drafts.find(draft => draft.id === selectedId) ?? drafts[0];
}

export function parseScopeFolders(text: string): string[] {
  return text.split('\n').filter(line => line !== '');
}

export function formatWarnings(warnings?: readonly ChatWarning[]): string {
  if (!warnings?.length) return '';
  return warnings.map(warning => `${warning.folder} (${warning.operation}): ${warning.error}`).join('\n');
}

export function formatDraftJson(body?: DraftBody): string {
  return body ? JSON.stringify(body, null, 2) : '';
}

export function chatDisplayTitle(
  chat: Pick<ContentsChat, 'title' | 'project' | 'goal' | 'goal_seq' | 'goal_title'> | undefined,
  projects: readonly ProjectPrefix[] = [],
): string {
  if (chat?.goal && chat.goal_seq) {
    const number = goalLabel({ project: chat.project, id: chat.goal, seq: chat.goal_seq }, projects);
    return [number, chat.goal_title].filter(Boolean).join(' · ');
  }
  if (chat?.title) return chat.title;
  if (chat?.goal_seq && chat.goal_title) {
    return `${goalLabel({ project: chat.project, id: '', seq: chat.goal_seq }, projects)} · ${chat.goal_title}`;
  }
  return t('Goal 대화');
}

export function cumulativeUsageText(chat?: Pick<ContentsChat, 'uncached' | 'cached' | 'output'>) {
  const tokens = formatTurnTokens(chat);
  return {
    full: `${t('누적 사용량')} · ${tokens}`,
    foldLabel: `${t('사용량')} · ${tokens}`,
  };
}

export function useOptionalToasts(): ToastStore | null {
  try {
    return useToasts();
  } catch {
    return null;
  }
}

export async function executeChatChange(
  api: ApiClient,
  params: {
    chatId: number;
    source: string;
    action: ChatActionKind;
    fields?: { mode?: string; folders?: string[] };
  },
): Promise<{ warnings: string }> {
  const result = await api.post<ChatChangeResult>(
    `/design/${params.action}`,
    { chat: params.chatId, ...params.fields },
    { project: params.source },
  );
  if (result.status !== 200) {
    throw new Error(String(result.error || t('요청을 접수하지 못했습니다.')));
  }
  return { warnings: formatWarnings(result.warnings) };
}
