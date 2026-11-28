import { useCallback, useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { useApi, useDataSelector } from '../../data';
import { CountBadge, SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { NoticeRow } from './NoticeRow';
import { SetupNotice, useSetupNotice } from './SetupNotice';
import { RetroStart } from './RetroStart';
import { useInbox } from './useInbox';
import type { InboxRow } from './model';
import './inbox.css';

export function InboxScreen() {
  const { shown, dismiss, error } = useInbox(), api = useApi(), navigate = useNavigate();
  const visible = useDataSelector(state => state.visible), setup = useSetupNotice();
  const count = shown.length + Number(setup.needed);
  const [now, setNow] = useState(Date.now), [retro, setRetro] = useState<InboxRow | null>(null);
  const [actionError, setActionError] = useState(''), [result, setResult] = useState(''), [busy, setBusy] = useState(false);
  const pending = useRef(false), heading = useRef<HTMLHeadingElement>(null), buttons = useRef(new Map<string, HTMLButtonElement>());
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, [visible]);
  const remove = useCallback((row: InboxRow) => {
    const item = buttons.current.get(row.identity)?.closest('li');
    const next = item?.nextElementSibling || item?.previousElementSibling;
    const target = next?.querySelector<HTMLButtonElement>('.control-icon-button') || heading.current;
    dismiss([row]); target?.focus({ preventScroll: true });
  }, [dismiss]);
  const act = useCallback(async (row: InboxRow) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setActionError(''); setResult('');
    try {
      if (row.kind === 'design_ready') {
        const reply = await api.post<{ goal: string }>('/design/register', { chat: row.chat, draft: row.draft, revision: row.revision }, { project: row.project });
        setResult(t('Goal {0}를 등록했습니다.', reply.goal));
      } else {
        await api.post('/design/choice/answer', { chat: row.chat, source_turn_id: row.source_turn_id, request_id: crypto.randomUUID(),
          accepts_choices: true, answers: [{ option_id: 'go' }] }, { project: row.project });
      }
    } catch (failure) { setActionError(String((failure as Error).message)); }
    finally { pending.current = false; setBusy(false); }
  }, [api]);
  return <section className="inbox-screen" aria-label={t('받은편지함')}>
    <div className="inbox-heading"><h1 tabIndex={-1} ref={heading}>{t('받은편지함')}</h1><CountBadge count={count} label={`${t('받은편지함')} · ${count}`} />
      {shown.length > 0 && <SmallLabelButton icon="checkcheck" onPress={() => { dismiss(shown); heading.current?.focus({ preventScroll: true }); }}>{t('모두 읽음')}</SmallLabelButton>}</div>
    {(error || actionError) && <Callout kind="error">{error || actionError}</Callout>}
    {result && <p role="status">{result}</p>}
    <SetupNotice setup={setup} />
    {!count && <p className="inbox-empty">{t('볼 것이 없습니다')}</p>}
    <ul className="inbox-list">{shown.map(row => <NoticeRow key={row.identity} row={row} now={now} busy={busy || !!retro}
      buttons={buttons} onDismiss={remove} onAction={act} onRetro={setRetro} />)}</ul>
    {retro && <RetroStart row={retro} close={() => setRetro(null)} navigate={navigate} />}
  </section>;
}
