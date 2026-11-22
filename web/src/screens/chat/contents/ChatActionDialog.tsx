import { useRef, useState } from 'react';
import type { Key } from 'react-aria-components';
import { t } from '../../../app/language';
import { useApi } from '../../../data';
import { useReloadDraft } from '../../../header/ReloadBoundary';
import { Button, MultilineInput } from '../../../parts/controls';
import { Callout, ModalDialog, SelectionList } from '../../../parts/surfaces';
import { executeChatChange, parseScopeFolders, useOptionalToasts } from './model';
import type { DialogActionKind, PendingChatAction } from './types';

function dialogCopy(kind: DialogActionKind) {
  if (kind === 'scope') {
    return {
      title: t('대화 설정'),
      description: t('이 대화의 범위만 바꿉니다.'),
      confirm: t('저장'),
      variant: 'primary' as const,
    };
  }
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

function ScopeFields({ mode, folders, busy, onModeChange, onFoldersChange }: {
  mode: string;
  folders: string;
  busy: boolean;
  onModeChange: (value: string) => void;
  onFoldersChange: (value: string) => void;
}) {
  const modes = [
    { id: 'sandbox', label: t('안전 모드') },
    { id: 'unrestricted', label: t('자유 모드') },
  ];
  return <div className="chat-scope-form">
    <SelectionList label={t('모드')} items={modes} selectedKey={mode} isDisabled={busy}
      onSelectionChange={(key: Key | null) => { if (key !== null) onModeChange(String(key)); }} />
    <MultilineInput label={t('작업 폴더 (한 줄에 하나)')} value={folders} onChange={onFoldersChange}
      isDisabled={busy} rows={4} />
  </div>;
}

function ActionDialogContent({ pending, onClose, onDeleted, onWarning }: {
  pending: PendingChatAction;
  onClose: () => void;
  onDeleted?: (chatId: number, source: string) => void;
  onWarning?: (message: string) => void;
}) {
  const api = useApi(), toasts = useOptionalToasts();
  const initialMode = pending.chat.mode === 'unrestricted' ? 'unrestricted' : 'sandbox';
  const initialFolders = (pending.chat.folders ?? []).join('\n');
  const [mode, setMode] = useState(initialMode);
  const [folders, setFolders] = useState(initialFolders);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const inFlight = useRef<Promise<void> | null>(null);
  const copy = dialogCopy(pending.kind);
  useReloadDraft(
    () => pending.kind === 'scope' && (mode !== initialMode || folders !== initialFolders),
    () => inFlight.current ?? Promise.resolve(),
  );

  async function confirm() {
    if (inFlight.current) return;
    setBusy(true);
    setError('');
    const fields = pending.kind === 'scope'
      ? { mode, folders: parseScopeFolders(folders) }
      : undefined;
    const request = executeChatChange(api, {
      chatId: pending.chat.id, source: pending.source, action: pending.kind, fields,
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
      <Button autoFocus={pending.kind !== 'scope'} isDisabled={busy} onPress={onClose}>{t('취소')}</Button>
      <Button variant={copy.variant} isBusy={busy} onPress={() => { void confirm(); }}>{copy.confirm}</Button>
    </>}>
    {pending.kind === 'scope' && <ScopeFields mode={mode} folders={folders} busy={busy}
      onModeChange={setMode} onFoldersChange={setFolders} />}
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
