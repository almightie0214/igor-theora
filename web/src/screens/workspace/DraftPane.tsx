import { useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import {
  CopyDraftJsonButton, DraftReaderDialog, activeDrafts, resolveSelectedDraft,
  useDraftSelection, useOptionalToasts,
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
export function DraftPane({ target, detail }: { target?: Target; detail: ReadState<DesignDetail> }) {
  const api = useApi(), toasts = useOptionalToasts(), pending = useRef(false);
  const chatId = draftChatId(target, detail);
  const [copyError, setCopyError] = useState('');
  const [state, setState] = useState({ key: '', busy: false, error: '', result: '' });
  const drafts = activeDrafts(detail.data?.drafts);
  const [selected, setSelected] = useDraftSelection(target?.project ?? '', chatId, drafts);
  const draft = resolveSelectedDraft(drafts, selected);
  const key = JSON.stringify([target?.project, detail.data?.chat.id, draft?.id, draft?.revision]);
  const current = state.key === key ? state : { busy: false, error: '', result: '' };
  async function send() {
    if (!draft || !target || !detail.data || pending.current || !detail.fresh || current.result) return;
    pending.current = true; setState({ key, busy: true, error: '', result: '' });
    try {
      const response = await api.post(draft.ready ? '/design/register' : '/design/send', draft.ready
        ? { chat: detail.data.chat.id, goal: draft.id, revision: draft.revision }
        : { chat: detail.data.chat.id, text: t('초안을 독립 검토해 주세요.'), request_id: crypto.randomUUID(), accepts_choices: true }, { project: target.project });
      if (response.status !== 200) throw new Error(String(response.error || t('요청을 접수하지 못했습니다.')));
      const result = draft.ready ? t('Goal {0}를 등록했습니다.', response.goal) : t('독립 검토를 요청했습니다.');
      if (draft.ready) toasts?.show({ title: result, kind: 'info' });
      setState({ key, busy: false, error: '', result });
    } catch (error) { setState({ key, busy: false, error: String((error as Error).message), result: '' }); }
    finally { pending.current = false; }
  }
  return <section className="workspace-draft" aria-label={t('초안')}>
    <h2>{t('초안')}</h2>
    {!target && <p>{t('Goal을 선택하세요')}</p>}
    <ReadFeedback detail={detail} />
    {!draft && target && <p>{t('설계자가 초안을 저장하면 여기에 보입니다.')}</p>}
    <DraftSummary draft={draft} drafts={drafts} project={target?.project ?? ''} chatId={chatId} select={setSelected}
      disabled={!detail.fresh || !!current.result} busy={current.busy} send={() => { void send(); }}
      onCopyError={setCopyError} />
    <DraftNotices copyError={copyError} error={current.error} result={current.result} />
  </section>;
}
