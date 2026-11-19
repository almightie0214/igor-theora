import { t } from '../../app/language';
import type { ApiClient } from '../../data/api';
import { ApiError } from '../../data/errors';
import { buildDraftFile } from './files';
import type { ChatTurn, DraftFile } from './types';

export function canStartQueueEdit(input: {
  composing: boolean; pendingSend: boolean; editing: boolean; text: string; files: readonly DraftFile[];
}) {
  return !input.composing && !input.pendingSend && !input.editing && input.text === '' && input.files.length === 0;
}
/** The compose owner supplies currentness including input revision, pending choice and editor identity. */
export async function executeQueueEdit(api: ApiClient, { turn, source, canStart, isCurrent, waitIdle, signal }: {
  turn: ChatTurn; source: string; canStart: () => boolean; isCurrent: () => boolean;
  waitIdle: () => Promise<void>; signal?: AbortSignal;
}) {
  if (!canStart()) throw new Error(t('작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 수정하세요'));
  await waitIdle();
  if (!isCurrent() || !canStart()) return null;
  const files: DraftFile[] = [];
  for (const item of turn.attachments ?? []) {
    const bytes = await api.getArrayBuffer(`/api/design/attachment/${item.id}`, { project: source, signal });
    if (!isCurrent() || !canStart()) return null;
    files.push(await buildDraftFile(item.name, item.mime, new Uint8Array(bytes)));
  }
  if (!isCurrent() || !canStart()) return null;
  return { target: { id: turn.id, edit_version: turn.edit_version ?? 0 }, text: turn.text ?? '', files };
}
export async function executeQueueCommand(api: ApiClient, { action, chatId, turn, source, isCurrent, reload }: {
  action: 'toggle' | 'cancel'; chatId: number; turn: ChatTurn; source: string;
  isCurrent: () => boolean; reload: () => Promise<void>;
}): Promise<ChatTurn | null> {
  const command = action === 'cancel' ? 'cancel' : turn.delivery === 'steer' ? 'hold' : 'now';
  const response = await api.post<{ input?: ChatTurn }>(`/design/queue/${command}`,
    { chat: chatId, turn: turn.id, edit_version: turn.edit_version ?? 0 }, { project: source })
    .catch(async error => {
      if (error instanceof ApiError && error.kind === 'conflict' && isCurrent()) await reload();
      throw error;
    });
  if (!isCurrent()) return null;
  await reload();
  return isCurrent() ? response.input ?? null : null;
}
