import { createContext, memo, useContext, useEffect, useId, useRef } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import type { TaskRef } from '../../data';
import { Icon } from '../../parts/controls';
import { runMeta } from '../../shell/names';
import { clock, stamp } from '../detail/labels';
import { EventBody } from './EventBody';
import { LogExpansion, useExpansion } from './expansion';
import { chipLabel, chipTone, commandResult, monoTools } from './format';
import type { LogResources } from './resources';
import type { Event, EventBody as Body, EventRow, Item, RunView } from './types';

export type LogContextValue = { taskRef: TaskRef; cache: LogResources<Body>; expansion: LogExpansion; active: boolean; address: string; focusRun: number };
export const LogContext = createContext<LogContextValue | null>(null);
function useLogContext() {
  const value = useContext(LogContext);
  if (!value) throw new Error('LogContext is required');
  return value;
}
export function useLogHeading(present = true) {
  const section = useRef<HTMLElement>(null), heading = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const node = heading.current, parent = section.current;
    if (!present || !node || !parent) return;
    const update = () => { const height = node.getBoundingClientRect().height; if (height > 0) parent.style.setProperty('--run-head', `${Math.ceil(height / 4) * 4}px`); };
    update();
    const observer = new ResizeObserver(update); observer.observe(node);
    return () => observer.disconnect();
  }, [present]);
  return { section, heading };
}
function Sentence({ event }: { event: Event }) {
  if (event.path !== undefined && event.added !== undefined) return <>
    {event.label === 'write_file' ? t('쓰기') : t('수정')}{' · '}<span className="task-log-mono">{event.path}</span>{' · '}
    <span className="task-log-add">+{event.added}</span>{event.removed !== undefined && <> <span className="task-log-del">−{event.removed}</span></>}
  </>;
  const command = commandResult(event);
  if (command) return <>{t('명령')}{' · '}<span className="task-log-mono">{command.command}</span></>;
  const action = monoTools.includes(event.label ?? '') || event.label === 'submit' ? chipLabel(event) : '';
  return <>{action}{action && event.text ? ' · ' : ''}<span className={monoTools.includes(event.label ?? '') ? 'task-log-mono' : undefined}>{event.text}</span></>;
}
function resultText(row: EventRow, open: boolean) {
  if (row.result) return row.result.result;
  const command = commandResult(row.event);
  if (command) return command.result;
  return row.event.kind === 'tool_call' ? open ? t('실행 중…') : '—' : '';
}
function EventLine({ row, open, expanded }: { row: EventRow; open: boolean; expanded: boolean }) {
  const event = row.result?.tone === 'error' ? { ...row.event, tone: 'error' } : row.event;
  const result = resultText(row, open);
  return <>
    <time title={stamp(event.at ?? '')}>{row.more && <span className="task-log-arrow" data-expanded={expanded}><Icon name="down" /></span>}{clock(event.at ?? '')}</time>
    <span className={`task-log-chip task-log-chip-${chipTone(event)}`}>{chipLabel(event)}</span>
    <span className="task-log-sentence" data-user><Sentence event={event} /></span>
    {(result || row.usage) && <span className="task-log-end">
      {result && <span data-tone={row.result?.tone ?? event.tone}>{result}</span>}
      {row.usage && <span title={row.usageTitle}>{row.usage}</span>}
    </span>}
  </>;
}
const LogRow = memo(function LogRow({ row, open, focused }: { row: EventRow; open: boolean; focused: boolean }) {
  const { taskRef, cache, expansion, active, address } = useLogContext();
  const [expanded, toggle] = useExpansion(expansion, row.key, focused), id = useId();
  const line = <EventLine row={row} open={open} expanded={expanded} />;
  return <div className="task-log-event" data-kind={row.event.kind} data-expanded={expanded && row.more}>
    {row.more ? <AriaButton className="task-log-line" aria-expanded={expanded} aria-controls={id}
      onPress={toggle}>{line}</AriaButton> : <div className="task-log-line">{line}</div>}
    {row.more && <div className="task-log-body" id={id} hidden={!expanded}>
      {expanded && <EventBody cache={cache} taskRef={taskRef} seq={row.seq} active={active}
        address={address} usageTitle={row.usageTitle} />}
    </div>}
  </div>;
});
const LogItem = memo(function LogItem({ item, open, focused }: { item: Item; open: boolean; focused: boolean }) {
  if ('event' in item) return <LogRow row={item} open={open} focused={focused} />;
  return <div className="task-log-commentary" data-user>{item.commentary.trimEnd()}
    {item.truncated && <>{'\n'}{t('미리보기 한도 도달')}</>}
  </div>;
});
export const RunSection = memo(function RunSection({ run, nested = false, ancestorFocused = false }: { run: RunView; nested?: boolean; ancestorFocused?: boolean }) {
  const { focusRun, active } = useLogContext();
  const { section, heading } = useLogHeading(!nested);
  const focused = run.run === focusRun || ancestorFocused;
  const meta = runMeta(run.header);
  useEffect(() => {
    if (run.run === focusRun && active) section.current?.scrollIntoView?.({ block: 'center' });
  }, [run.run, focusRun, active, section]);
  return <section ref={section} className={nested ? 'task-log-run task-log-nested' : 'task-log-run'} data-run={run.run}>
    <div ref={heading} className="task-log-heading">
      <span>{meta.role}</span>{run.model && <span data-user> · {run.model}{run.effort && ` · ${run.effort}`}</span>}
      {meta.extra && <span className="task-log-extra">{meta.extra}</span>}{meta.round && <span className="task-log-round">{meta.round}</span>}
    </div>
    {run.items.map(item => <LogItem key={item.key} item={item} open={run.open} focused={focused} />)}
    {run.open && <div className="task-log-waiting"><Icon name="spinner" className="task-log-spin" />{t('다음 이벤트 대기 중')}</div>}
    {run.gates.map(gate => <RunSection key={gate.run} run={gate} nested ancestorFocused={focused} />)}
  </section>;
});
