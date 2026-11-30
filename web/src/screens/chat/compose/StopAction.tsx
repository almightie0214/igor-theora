import { useEffect, useEffectEvent, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { IconButton } from '@astryxdesign/core/IconButton';
import { Square } from 'lucide-react';
import { t } from '../../../app/language';
import { LayoutFocus } from '../../../shell/LayoutFocus';
import { pendingTurn } from '../types';
import type { Composer } from './useComposer';

function ignoreEscape(event: KeyboardEvent, c: Composer) {
  return event.key !== 'Escape' || event.repeat || event.defaultPrevented || event.isComposing || c.owner.get(c.key).composing;
}
export function StopAction({ composer: c, empty, children }: { composer: Composer; empty: boolean; children: ReactNode }) {
  const turn = c.environment.turns.find(pendingTurn);
  const identity = JSON.stringify([c.key, turn?.id, c.session.active]);
  const [arm, setArm] = useState({ identity, armed: false });
  if (arm.identity !== identity) setArm({ identity, armed: false });
  const armed = arm.identity === identity && arm.armed;
  const setArmed = (value: boolean) => setArm({ identity, armed: value });
  const press = useRef<{ identity: string; at: number } | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const waiting = c.environment.stopping;
  const clear = () => { press.current = null; clearTimeout(timer.current); setArmed(false); };
  const stop = async () => {
    if (!turn || !c.chat || waiting || c.entry.busy) return;
    const slot = c.owner.slot(c.key);
    clear(); c.owner.patch(slot, { stopTarget: turn.id, error: '' });
    try { await c.api.post('/design/stop', { chat: c.chat, turn: turn.id }, { project: c.target.project }); c.refresh(); }
    catch (error) { c.owner.patch(slot, { stopTarget: undefined, error: error instanceof Error ? error.message : String(error) }); }
  };
  const onEscape = useEffectEvent((event: KeyboardEvent) => {
    if (ignoreEscape(event, c)) return;
    if (!turn || !c.session.active || c.entry.busy || waiting || document.querySelector('[role=dialog],:popover-open')) return;
    event.preventDefault();
    const previous = press.current, gap = previous ? event.timeStamp - previous.at : -1;
    if (previous?.identity === identity && gap >= 0 && gap <= 1000) { void stop(); return; }
    clear(); press.current = { identity, at: event.timeStamp }; setArmed(true);
    timer.current = setTimeout(clear, 1000);
  });
  useEffect(() => {
    document.addEventListener('keydown', onEscape);
    return () => { document.removeEventListener('keydown', onEscape); clearTimeout(timer.current); press.current = null; };
  }, [identity]);
  const showStop = (empty || armed) && (!!turn || waiting);
  const stopLabel = waiting ? t('생성 정리 중') : t('중지');
  return <LayoutFocus mode={String(showStop)} resolve={(_snapshot, root) =>
    root.querySelector<HTMLButtonElement>('button:not(:disabled):not([aria-disabled="true"])')
    ?? root.closest('.chat-pane')?.querySelector<HTMLTextAreaElement>('textarea:not(:disabled)') ?? null}>
    {showStop ? <IconButton variant="secondary" size="md" icon={<Square size={14} />}
      className={armed ? 'compose-stop-armed' : undefined}
      label={stopLabel} tooltip={stopLabel}
      isLoading={waiting} isDisabled={c.entry.busy}
      onClick={() => { void stop(); }} /> : children}
    <span role="status" className="compose-status">{armed && c.session.active ? t('한 번 더 누르면 중지') : ''}</span>
  </LayoutFocus>;
}
