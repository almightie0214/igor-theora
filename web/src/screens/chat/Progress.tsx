import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { KeyboardEvent, RefObject } from 'react';
import { ChatToolCalls } from '@astryxdesign/core/Chat';
import type { ChatToolCallStatus } from '@astryxdesign/core/Chat';
import { t } from '../../app/language';
import { useApi, useDataSelector, useTaskLog } from '../../data';
import type { ApiClient, LogEvent } from '../../data';
import { resolveDeliveryStatus } from '../chat-files';
import { useFollow } from '../log/useFollow';
import { pendingTurn } from './types';
import type { Turn } from './types';
import { useWorkChain, validRun, WorkStatus } from './RunWork';
import { useWorkCalls } from './WorkEvents';
import { elapsed } from './workRows';

export const ProgressClockContext = createContext({ now: () => Date.now(), start(tick: () => void) {
  const timer = window.setInterval(tick, 1000);
  return () => window.clearInterval(timer);
} });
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
function progressText(turn: Turn, time: string, stopped: boolean) {
  if (!pendingTurn(turn)) return turn.error ? t('작업 기록') : t('{0} 동안 작업', time);
  if (stopped) return t('엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.');
  return `${turn.run_id ? t('생각 중') : t('시작하는 중')} · ${time}`;
}
function headStatus(turn: Turn, pending: boolean, stopped: boolean): ChatToolCallStatus {
  if (pending) return stopped ? 'pending' : 'running';
  return turn.error ? 'error' : 'complete';
}
type EventBody = { kind?: string; text?: string };
type ConfirmState = { scope: string; checked: Set<number>; applied: boolean };
function isRegularModelRequest(body: EventBody) {
  return body.kind === 'model_request'
    && typeof body.text === 'string'
    && !body.text.split('\n\n', 2)[1]?.startsWith('user:\n# 요약할 기록\n');
}
async function inspectModelRequest(
  api: ApiClient, project: string, seq: number, signal: AbortSignal,
): Promise<'regular' | 'checkpoint' | 'aborted'> {
  try {
    const body = await api.get<EventBody>(`/api/design/log?event=${seq}`, { project, signal });
    if (signal.aborted) return 'aborted';
    return isRegularModelRequest(body) ? 'regular' : 'checkpoint';
  } catch {
    return signal.aborted ? 'aborted' : 'checkpoint';
  }
}
function useConfirmInput(
  events: readonly LogEvent[], project: string, run: number | undefined, enabled: boolean, onApplied?: () => void,
) {
  const api = useApi();
  const seqs = useMemo(
    () => events.filter(event => event.kind === 'model_request' && typeof event.seq === 'number').map(event => event.seq),
    [events],
  );
  const seqsRef = useRef<readonly number[]>(seqs);
  const onAppliedRef = useRef(onApplied);
  useEffect(() => { seqsRef.current = seqs; }, [seqs]);
  useEffect(() => { onAppliedRef.current = onApplied; }, [onApplied]);
  const scope = `${project}:${run ?? 0}`;
  const stateRef = useRef<ConfirmState>({ scope: '', checked: new Set(), applied: false });
  const controllerRef = useRef<AbortController | null>(null);
  const drainingRef = useRef(false);
  const drain = useCallback(() => {
    const controller = controllerRef.current, state = stateRef.current;
    if (drainingRef.current || state.applied || !controller || controller.signal.aborted) return;
    if (!seqsRef.current.some(seq => !state.checked.has(seq))) return;
    drainingRef.current = true;
    void (async () => {
      try {
        while (!controller.signal.aborted && stateRef.current === state && !state.applied) {
          const seq = seqsRef.current.find(item => !state.checked.has(item));
          if (seq === undefined) break;
          const result = await inspectModelRequest(api, project, seq, controller.signal);
          if (result === 'aborted' || stateRef.current !== state) return;
          state.checked.add(seq);
          if (result === 'regular') { state.applied = true; onAppliedRef.current?.(); return; }
        }
      } finally {
        drainingRef.current = false;
        if (!controller.signal.aborted && stateRef.current === state && !state.applied
          && seqsRef.current.some(item => !state.checked.has(item))) drain();
      }
    })();
  }, [api, project]);
  useEffect(() => {
    if (stateRef.current.scope !== scope) stateRef.current = { scope, checked: new Set(), applied: false };
    if (!enabled) { controllerRef.current?.abort(); controllerRef.current = null; return; }
    const controller = new AbortController();
    controllerRef.current = controller;
    drain();
    return () => { controller.abort(); if (controllerRef.current === controller) controllerRef.current = null; };
  }, [enabled, scope, drain]);
  useEffect(() => { if (enabled) drain(); }, [enabled, seqs, drain]);
}
function useProgress(turn: Turn, project: string, active: boolean, open: boolean, applied = false, onApplied?: () => void) {
  const clock = useContext(ProgressClockContext), [now, setNow] = useState(clock.now);
  const visible = useDataSelector(state => state.visible);
  const pending = pendingTurn(turn);
  const stopped = useDataSelector(useCallback(
    state => !turn.run_id && state.sources[project]?.engine?.state === 'stopped',
    [project, turn.run_id],
  ));
  const run = validRun(turn.run_id) ? turn.run_id : undefined;
  const log = useTaskLog({ project, design: true, run: run ?? 0 }, active && visible && run !== undefined && (open || pending));
  const events = useMemo(() => log.runs.flatMap(item => item.events), [log.runs]);
  const needsConfirm = active && visible && pending && run !== undefined
    && !applied && resolveDeliveryStatus(turn, false) === 'applying';
  useConfirmInput(events, project, run, needsConfirm, onApplied);
  useEffect(() => {
    if (!active || !visible || !pending || stopped) return;
    return clock.start(() => setNow(clock.now()));
  }, [active, visible, pending, stopped, clock]);
  const time = elapsed(turn.created_at, pending ? now : Date.parse(turn.answered_at ?? ''));
  return { log, events, run, pending, time, status: headStatus(turn, pending, stopped), text: progressText(turn, time, stopped) };
}
function doingText(commentary: string | undefined, events: readonly LogEvent[]) {
  return ` · ${commentary?.trimEnd().split('\n').at(-1) || activity(events)}`;
}
/** After the log is read (open or pending) the head counts the rows already read; before that it is the progress text. */
function headLabel(read: boolean, count: number, time: string, text: string) {
  return read && count > 0 ? t('작업 {0}개 · {1}', count, time) : text;
}
/** The summary row stops being a button once the group header appears; keyboard focus is handed over to it. */
function useWorkToggle(box: RefObject<HTMLDivElement | null>, grouped: boolean, open: boolean, flip: () => void) {
  const handoff = useRef(false);
  useLayoutEffect(() => {
    if (!grouped || !handoff.current) return;
    handoff.current = false;
    const node = box.current;
    if (node && (document.activeElement === node || document.activeElement === document.body)) {
      node.querySelector<HTMLElement>('[aria-expanded]')?.focus({ preventScroll: true });
    }
  }, [box, grouped]);
  const toggle = () => {
    handoff.current = !open && document.activeElement === box.current;
    flip();
  };
  const press = (event: KeyboardEvent) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    event.preventDefault();
    toggle();
  };
  return { toggle, press };
}
/** One ChatToolCalls row. Before the log is read (folded finished turn) or with fewer than two rows, its single
 * summary call carries the progress text and the row itself is the toggle; with two or more rows the Astryx group
 * header takes over and its label is "작업 n개 · 경과". Counts come only from records already read. */
export function Progress({ turn, project, active, commentary, applied, onApplied }: {
  turn: Turn; project: string; active: boolean; commentary?: string; applied?: boolean; onApplied?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const visible = useDataSelector(state => state.visible);
  const { log, events, run, pending, time, status, text } = useProgress(turn, project, active, open, applied, onApplied);
  const workActive = active && visible && open;
  const chain = useWorkChain(log, project, workActive, run);
  const box = useRef<HTMLDivElement>(null);
  const doing = pending ? doingText(commentary, events) : '';
  const runs = chain.missing ? null : chain.runs;
  const work = useWorkCalls(runs ?? [], project, workActive, doing && time + doing);
  const follow = useFollow(box, String(run ?? 'work'), workActive, work.count, runs, 0, { startAtTop: true });
  const label = headLabel(open || pending, work.count, time, text) + doing;
  const grouped = work.calls.length >= 2;
  const { toggle, press } = useWorkToggle(box, grouped, open, () => { if (open) follow.capture(); setOpen(!open); });
  if (!turn.run_id) return <section className="chat-work" aria-label={t('작업 기록')}>
    <ChatToolCalls role="status" className="chat-work-calls" calls={[{ key: 'progress', name: text, status }]} />
  </section>;
  return <section className="chat-work" aria-label={t('작업 기록')}>
    {grouped
      ? <ChatToolCalls ref={box} className="chat-work-calls" onScroll={follow.onScroll} calls={work.calls} label={label}
        isExpanded={open} onExpandedChange={toggle} />
      : <ChatToolCalls ref={box} className="chat-work-calls" onScroll={follow.onScroll} calls={[{ key: 'summary', name: label, status }]}
        role="button" tabIndex={0} aria-label={label} aria-expanded={open} onClick={toggle} onKeyDown={press} />}
    {open && work.calls.length === 1 && <ChatToolCalls calls={work.calls} />}
    {open && <WorkStatus chain={chain} active={workActive} />}
  </section>;
}
