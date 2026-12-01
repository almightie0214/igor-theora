import { useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi } from '../../data';
import { IconButton, SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import {
  CopyDraftJsonButton, DraftReaderDialog, activeDrafts, resolveSelectedDraft,
  useDraftRegister, useDraftSelection,
} from '../chat/contents';
import type { ContentsDraft } from '../chat/contents';
import type { Target } from './navigation';
import type { DesignDetail } from './details';
import type { ReadState } from './types';

function DraftSummary({ draft, drafts, project, chatId, select, disabled, busy, send, onCopyError }: {
  draft?: ContentsDraft; drafts: readonly ContentsDraft[]; project: string; chatId?: number; select: (id: string) => void;
  disabled: boolean; busy: boolean; send: () => void; onCopyError: (message: string) => void;
}) {
  if (!draft) return null;
  return <>
    {drafts.length > 1 && <nav className="chat-draft-list" aria-label={t('초안 목록')}>{drafts.map(entry => <SmallLabelButton key={entry.id}
      aria-pressed={entry.id === draft.id} onPress={() => select(entry.id)}>{entry.title || entry.id}</SmallLabelButton>)}</nav>}
    <h3 data-user>{draft.title || draft.id} · r{draft.revision}</h3>
    <p data-user>{draft.body?.summary}</p>
    <div className="chat-draft-actions">
      <DraftReaderDialog drafts={drafts} selectedId={draft.id} onSelectDraft={select} project={project} chatId={chatId} />
      <CopyDraftJsonButton body={draft.body} onError={onCopyError} />
      <SmallLabelButton isDisabled={disabled} isBusy={busy} onPress={send}>{draft.ready ? t('등록') : t('독립 검토 요청')}</SmallLabelButton>
    </div>
  </>;
}
function ReadFeedback({ detail }: { detail: ReadState<DesignDetail> }) {
  return <>{detail.phase === 'loading' && <p role="status">{t('불러오는 중…')}</p>}
    {detail.error && <Callout kind="error">{detail.error}</Callout>}</>;
}
function DraftNotices({ copyError, error, result }: { copyError: string; error: string; result: string }) {
  return <>
    {copyError && <Callout kind="error">{copyError}</Callout>}
    {error && <Callout kind="error">{error}</Callout>}
    {result && <p role="status">{result}</p>}
  </>;
}
function draftChatId(target: Target | undefined, detail: ReadState<DesignDetail>): number | undefined {
  return detail.data?.chat.id ?? (target?.kind === 'chat' ? target.chat : undefined);
}
type ReviewEntry = { busy: boolean; error: string; result: string };
const IDLE_REVIEW: ReviewEntry = { busy: false, error: '', result: '' };
function useReviewRequest(project: string, chatId: number | undefined, draft: ContentsDraft | undefined, fresh: boolean) {
  const api = useApi(), pending = useRef(new Set<string>());
  const [states, setStates] = useState<Readonly<Record<string, ReviewEntry>>>({});
  const key = JSON.stringify([project, chatId, draft?.id, draft?.revision]);
  const entry = states[key] ?? IDLE_REVIEW;
  const canSubmit = Boolean(project && chatId && chatId > 0 && draft && !draft.ready);
  const disabled = !canSubmit || !fresh || entry.busy || Boolean(entry.result);
  async function run() {
    if (!canSubmit || !chatId || !fresh || pending.current.has(key) || entry.result) return;
    const requestKey = key;
    pending.current.add(requestKey);
    setStates(prev => ({ ...prev, [requestKey]: { busy: true, error: '', result: '' } }));
    try {
      const response = await api.post('/design/send', {
        chat: chatId, text: t('초안을 독립 검토해 주세요.'), request_id: crypto.randomUUID(), accepts_choices: true,
      }, { project });
      if (response.status !== 200) throw new Error(String(response.error || t('요청을 접수하지 못했습니다.')));
      setStates(prev => ({ ...prev, [requestKey]: { busy: false, error: '', result: t('독립 검토를 요청했습니다.') } }));
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      setStates(prev => ({ ...prev, [requestKey]: { busy: false, error: message, result: '' } }));
    } finally { pending.current.delete(requestKey); }
  }
  return { busy: entry.busy, disabled, error: entry.error, result: entry.result, submit: () => { void run(); } };
}
export function DraftPane({ target, detail, onClose }: { target?: Target; detail: ReadState<DesignDetail>; onClose?: () => void }) {
  const project = target?.project ?? '';
  const chatId = draftChatId(target, detail);
  const detailChatId = detail.data?.chat.id;
  const [copyError, setCopyError] = useState('');
  const drafts = activeDrafts(detail.data?.drafts);
  const [selected, setSelected] = useDraftSelection(project, chatId, drafts);
  const draft = resolveSelectedDraft(drafts, selected);
  const registration = useDraftRegister({ project, chatId: detailChatId, draft, fresh: detail.fresh });
  const review = useReviewRequest(project, detailChatId, draft, detail.fresh);
  const action = draft?.ready ? registration : review;
  return <section className="workspace-draft" aria-label={t('초안')}>
    <header className="workspace-draft-head"><h2>{t('초안')}</h2>
      {onClose && <IconButton size="small" icon="x" label={t('초안 닫기')} onPress={onClose} />}</header>
    {!target && <p>{t('Goal을 선택하세요')}</p>}
    <ReadFeedback detail={detail} />
    <DraftSummary draft={draft} drafts={drafts} project={project} chatId={chatId} select={setSelected}
      disabled={action.disabled} busy={action.busy} send={action.submit} onCopyError={setCopyError} />
    <DraftNotices copyError={copyError} error={action.error} result={action.result} />
  </section>;
}
