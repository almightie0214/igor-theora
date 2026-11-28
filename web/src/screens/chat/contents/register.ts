import { useRef, useState } from 'react';
import { t } from '../../../app/language';
import { useApi } from '../../../data';
import { useOptionalToasts } from './model';
import type { ContentsDraft } from './types';

type DraftRegisterTarget = {
  project: string;
  chatId?: number;
  draft?: Pick<ContentsDraft, 'id' | 'revision' | 'ready'>;
  fresh: boolean;
};

export type DraftRegistration = {
  readonly busy: boolean;
  readonly disabled: boolean;
  readonly error: string;
  readonly result: string;
  readonly submit: () => void;
};

type RegisterEntry = { busy: boolean; error: string; result: string };
type RegisterResponse = { goal?: string; status: number; error?: string };

const IDLE: RegisterEntry = { busy: false, error: '', result: '' };

export function useDraftRegister({ project, chatId, draft, fresh }: DraftRegisterTarget): DraftRegistration {
  const api = useApi(), toasts = useOptionalToasts();
  const pending = useRef(new Set<string>());
  const [states, setStates] = useState<Readonly<Record<string, RegisterEntry>>>({});
  const key = JSON.stringify([project, chatId, draft?.id, draft?.revision]);
  const entry = states[key] ?? IDLE;
  const canSubmit = Boolean(project && chatId && chatId > 0 && draft?.ready);
  const disabled = !canSubmit || !fresh || entry.busy || Boolean(entry.result);

  async function run() {
    if (!canSubmit || !draft || !chatId || !fresh || pending.current.has(key) || entry.result) return;
    const requestKey = key;
    const draftId = draft.id, revision = draft.revision;
    pending.current.add(requestKey);
    setStates(prev => ({ ...prev, [requestKey]: { busy: true, error: '', result: '' } }));
    try {
      const response = await api.post<RegisterResponse>(
        '/design/register',
        { chat: chatId, draft: draftId, revision },
        { project },
      );
      if (response.status !== 200) throw new Error(String(response.error || t('요청을 접수하지 못했습니다.')));
      const result = t('Goal {0}를 등록했습니다.', response.goal ?? draftId);
      toasts?.show({ title: result, kind: 'info' });
      setStates(prev => ({ ...prev, [requestKey]: { busy: false, error: '', result } }));
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      setStates(prev => ({ ...prev, [requestKey]: { busy: false, error: message, result: '' } }));
    } finally {
      pending.current.delete(requestKey);
    }
  }

  return {
    busy: entry.busy,
    disabled,
    error: entry.error,
    result: entry.result,
    submit: () => { void run(); },
  };
}
