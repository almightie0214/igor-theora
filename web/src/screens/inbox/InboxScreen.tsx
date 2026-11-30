import { useCallback, useEffect, useRef, useState } from 'react';
import { Text } from '@astryxdesign/core/Text';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import { useApi, useDataSelector } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { focusVisible, screenHeading } from '../../shell/ScreenRegion';
import { NoticeRow } from './NoticeRow';
import { SetupNotice, useSetupNotice } from './SetupNotice';
import { RetroStart } from './RetroStart';
import { useInbox } from './useInbox';
import type { InboxRow } from './model';
import './inbox.css';

/** 받은편지함 본문에는 제목이 없다. 줄을 다 치우면 초점은 머리 줄 heading으로 간다. */
const headerHeading = () => screenHeading(document.body);

export function InboxScreen() {
  const { shown, dismiss, error } = useInbox(), api = useApi(), navigate = useNavigate();
  const visible = useDataSelector(state => state.visible), setup = useSetupNotice();
  const count = shown.length + Number(setup.needed);
  const [now, setNow] = useState(Date.now), [retro, setRetro] = useState<InboxRow | null>(null);
  const [actionError, setActionError] = useState(''), [result, setResult] = useState(''), [busy, setBusy] = useState(false);
  const pending = useRef(false), buttons = useRef(new Map<string, HTMLButtonElement>());
  useEffect(() => {
    if (!visible) return;
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, [visible]);
  const remove = useCallback((row: InboxRow) => {
    const item = buttons.current.get(row.identity)?.closest('li');
    const next = item?.nextElementSibling || item?.previousElementSibling;
    const target = next?.querySelector<HTMLButtonElement>('.control-icon-button');
    dismiss([row]);
    if (target) target.focus({ preventScroll: true }); else focusVisible(headerHeading());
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
    {count > 0 && <div className="inbox-top">
      <Text color="secondary">{t('알림 {0}개', count)}<span className="inbox-hint"> · {t('누르면 해당 Goal이나 설정으로 갑니다')}</span></Text>
      {shown.length > 0 && <SmallLabelButton icon="checkcheck" onPress={() => { dismiss(shown); focusVisible(headerHeading()); }}>{t('모두 읽음')}</SmallLabelButton>}
    </div>}
    {(error || actionError) && <Callout kind="error">{error || actionError}</Callout>}
    {result && <p role="status">{result}</p>}
    <SetupNotice setup={setup} />
    {!count && <p className="inbox-empty">{t('볼 것이 없습니다')}</p>}
    <ul className="inbox-list">{shown.map(row => <NoticeRow key={row.identity} row={row} now={now} busy={busy || !!retro}
      buttons={buttons} onDismiss={remove} onAction={act} onRetro={setRetro} />)}</ul>
    {retro && <RetroStart row={retro} close={() => setRetro(null)} navigate={navigate} />}
  </section>;
}
