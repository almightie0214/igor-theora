import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useDataSelector, useTaskLog } from '../../data';
import type { LogEvent } from '../../data';
import { Icon, SmallLabelButton } from '../../parts/controls';
import { useFollow } from '../log/useFollow';
import { pendingTurn } from './types';
import type { Turn } from './types';
import { RunWork, useWorkChain, validRun } from './RunWork';
import { workRows } from './workRows';

export const ProgressClockContext = createContext({ now: () => Date.now(), start(tick: () => void) {
  const timer = window.setInterval(tick, 1000);
  return () => window.clearInterval(timer);
} });
export function elapsed(start?: string, end = Date.now()) {
  const seconds = Math.max(0, Math.floor((end - Date.parse(start ?? '')) / 1000));
  if (!Number.isFinite(seconds)) return '—';
  if (seconds >= 3600) return t('{0}시간 {1}분', Math.floor(seconds / 3600), Math.floor(seconds % 3600 / 60));
  if (seconds >= 60) return t('{0}분 {1}초', Math.floor(seconds / 60), seconds % 60);
  return t('{0}초', seconds);
}
export function toolActivity(event: LogEvent) {
  const labels: Record<string, string> = { read_file: t('파일을 읽는 중'), list_dir: t('폴더를 보는 중'),
    search: t('검색하는 중'), save_draft: t('초안을 저장하는 중'), reply: t('답을 정리하는 중') };
  const label = String(event.label ?? ''), path = ['read_file', 'list_dir', 'search'].includes(label)
    ? ' · ' + Array.from(String(event.text ?? '')).slice(0, 60).join('') : '';
  return (labels[label] ?? label + t(' 실행 중')) + path;
}
export function activity(events: readonly LogEvent[]) {
  const calls = new Map<unknown, LogEvent>();
  let text = t('시작하는 중');
  for (const event of events) {
    if (event.kind === 'tool_call') { calls.set(event.call ?? event.seq, event); text = toolActivity(event); }
    else if (event.kind === 'tool_result') {
      calls.delete(event.call ?? [...calls.keys()].at(-1));
      const last = [...calls.values()].at(-1);
      text = last ? toolActivity(last) : t('모델 응답을 기다리는 중');
    } else if (event.kind === 'model_request') text = t('모델 응답을 기다리는 중');
  }
  return text;
}
function progressText(turn: Turn, now: number, stopped: boolean) {
  if (!pendingTurn(turn)) return turn.error ? t('작업 기록') : t('{0} 동안 작업', elapsed(turn.created_at, Date.parse(turn.answered_at ?? '')));
  if (stopped) return t('엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.');
  return `${turn.run_id ? t('생각 중') : t('시작하는 중')} · ${elapsed(turn.created_at, now)}`;
}
function useProgress(turn: Turn, project: string, active: boolean, open: boolean) {
  const clock = useContext(ProgressClockContext), [now, setNow] = useState(clock.now);
  const visible = useDataSelector(state => state.visible);
  const pending = pendingTurn(turn);
  const stopped = useDataSelector(useCallback(
    state => !turn.run_id && state.sources[project]?.engine?.state === 'stopped',
    [project, turn.run_id],
  ));
  const run = validRun(turn.run_id) ? turn.run_id : undefined;
  const log = useTaskLog({ project, goal: 'theora-designer', task: 'designer', run }, active && visible && run !== undefined && (open || pending));
  useEffect(() => {
    if (!active || !visible || !pending || stopped) return;
    return clock.start(() => setNow(clock.now()));
  }, [active, visible, pending, stopped, clock]);
  return { log, run, pending, text: progressText(turn, now, stopped) };
}
export function Progress({ turn, project, active, commentary }: { turn: Turn; project: string; active: boolean; commentary?: string }) {
  const [open, setOpen] = useState(false);
  const visible = useDataSelector(state => state.visible);
  const { log, run, pending, text } = useProgress(turn, project, active, open);
  const workActive = active && visible && open;
  const chain = useWorkChain(log, project, workActive, run);
  const box = useRef<HTMLDivElement>(null);
  const count = chain.missing ? 0 : chain.runs.reduce((total, item) => total + workRows(item.events).length, 0);
  const follow = useFollow(box, String(run ?? 'work'), workActive, count, chain.missing ? null : chain.runs, 0, { startAtTop: true });
  const events = log.runs.flatMap(item => item.events);
  const toggle = () => { if (open) follow.capture(); setOpen(!open); };
  return <section className="chat-progress" aria-label={t('작업 기록')}>
    {turn.run_id ? <SmallLabelButton className="chat-progress-head" aria-expanded={open} onPress={toggle}>
      {pending && <Icon name="spinner" className="chat-working" />}{text}{pending && <span data-user> · {commentary?.trimEnd().split('\n').at(-1) || activity(events)}</span>}
      <Icon name="down" className={open ? 'chat-progress-arrow' : 'chat-progress-arrow folded'} />
    </SmallLabelButton> : <p role="status">{text}</p>}
    <div ref={box} hidden={!open} inert={!open} className="chat-work-log" onScroll={follow.onScroll}>
      <RunWork chain={chain} project={project} active={workActive} />
    </div>
  </section>;
}
