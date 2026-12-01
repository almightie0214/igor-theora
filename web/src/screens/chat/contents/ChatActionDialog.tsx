import { useRef, useState } from 'react';
import { t } from '../../../app/language';
import { useApi } from '../../../data';
import { Button } from '../../../parts/controls';
import { Callout, ModalDialog } from '../../../parts/surfaces';
import { executeChatChange, useOptionalToasts } from './model';
import type { DialogActionKind, PendingChatAction } from './types';

function dialogCopy(kind: DialogActionKind) {
  if (kind === 'delete') {
    return {
      title: t('대화 삭제'),
      description: t('대화·첨부·초안을 삭제할까요? Goal과 실행 기록은 남습니다.'),
      confirm: t('삭제'),
      variant: 'dangerConfirm' as const,
    };
  }
  return {
    title: t('대화 초기화'),
    description: t('이전 완료 턴을 다음 문맥에서 빼고 checkpoint를 비울까요? 화면 기록과 초안은 남습니다.'),
    confirm: t('초기화'),
    variant: 'primary' as const,
  };
}

function ActionDialogContent({ pending, onClose, onDeleted, onWarning }: {
  pending: PendingChatAction;
  onClose: () => void;
  onDeleted?: (chatId: number, source: string) => void;
  onWarning?: (message: string) => void;
}) {
  const api = useApi(), toasts = useOptionalToasts();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const inFlight = useRef<Promise<void> | null>(null);
  const copy = dialogCopy(pending.kind);

  async function confirm() {
    if (inFlight.current) return;
    setBusy(true);
    setError('');
    const request = executeChatChange(api, {
      chatId: pending.chat.id, source: pending.source, action: pending.kind,
    }).then(({ warnings }) => {
      if (warnings) {
        toasts?.show({ kind: 'error', title: warnings });
        onWarning?.(warnings);
      }
      onClose();
      if (pending.kind === 'delete') onDeleted?.(pending.chat.id, pending.source);
    });
    inFlight.current = request.catch(() => {});
    try {
      await request;
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : String(failure));
    } finally {
      inFlight.current = null;
      setBusy(false);
    }
  }

  return <ModalDialog isOpen onOpenChange={open => { if (!open && !busy) onClose(); }}
    title={copy.title} description={copy.description} isKeyboardDismissDisabled={busy}
    footer={<>
      <Button autoFocus isDisabled={busy} onPress={onClose}>{t('취소')}</Button>
      <Button variant={copy.variant} isBusy={busy} onPress={() => { void confirm(); }}>{copy.confirm}</Button>
    </>}>
    {error && <Callout kind="error">{error}</Callout>}
  </ModalDialog>;
}

export type ChatActionDialogProps = {
  pending: PendingChatAction | null;
  onClose: () => void;
  onDeleted?: (chatId: number, source: string) => void;
  onWarning?: (message: string) => void;
};

export function ChatActionDialog({ pending, onClose, onDeleted, onWarning }: ChatActionDialogProps) {
  if (!pending) return null;
  return <ActionDialogContent key={pending.id} pending={pending} onClose={onClose}
    onDeleted={onDeleted} onWarning={onWarning} />;
}
