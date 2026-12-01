import { useCallback, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import type { ChatToolCallItem } from '@astryxdesign/core/Chat';
import { t } from '../../app/language';
import type { LogEvent, LogRun } from '../../data';
import { Callout } from '../../parts/surfaces';
import { UsageDetail, UsageSummary } from '../log/EventBody';
import { useRead } from '../workspace/useRead';
import type { ReadState } from '../workspace/types';
import { ChatMarkdown } from './turns/ChatMarkdown';
import { elapsed, workRows } from './workRows';

type EventBody = { text: string; format?: string };
function EventContent({ read, fallback, usageTitle, project }: {
  read?: ReadState<EventBody>; fallback: string; usageTitle?: string; project: string;
}) {
  const body = read?.data?.text ?? fallback;
  return <>
    {read?.phase === 'loading' && <p role="status">{t('불러오는 중…')}</p>}
    {read?.error && <Callout kind="error">{read.error}</Callout>}
    {read?.data?.format === 'markdown'
      ? <ChatMarkdown text={body} project={project} />
      : body && <pre data-user>{body}</pre>}
    <UsageDetail title={usageTitle} />
  </>;
}
/** ChatToolCalls mounts a row body only while that row is open; the mount is the open signal for its read. */
function OpenSignal({ id, onOpen, children }: { id: string; onOpen: (id: string, open: boolean) => void; children: ReactNode }) {
  useEffect(() => { onOpen(id, true); return () => onOpen(id, false); }, [id, onOpen]);
  return children;
}
function eventState(event: LogEvent, events: readonly LogEvent[], open: boolean): Pick<ChatToolCallItem, 'status' | 'duration'> {
  if (event.tone === 'error' || event.kind === 'error') return { status: 'error' };
  if (event.kind !== 'tool_call') return { status: 'complete' };
  const result = events.find(item => item.kind === 'tool_result' && item.seq > event.seq
    && (event.call === undefined || item.call === event.call));
  if (!result) return { status: open ? 'running' : 'complete' };
  const duration = elapsed(String(event.at ?? ''), Date.parse(String(result.at ?? '')));
  return duration === '—' ? { status: 'complete' } : { status: 'complete', duration };
}
/** Linked runs become one oldest-first list; an open run ends with a running waiting row. */
export function useWorkCalls(runs: readonly LogRun[], project: string, active: boolean, waiting = '') {
  const [opened, setOpened] = useState<ReadonlySet<string>>(() => new Set());
  const mark = useCallback((id: string, open: boolean) => setOpened(current => {
    if (current.has(id) === open) return current;
    const next = new Set(current);
    if (open) next.add(id); else next.delete(id);
    return next;
  }), []);
  const rows = runs.flatMap(run => workRows(run.events).map(row => ({ row, run, key: `${run.run}:${row.key}` })));
  const reads = useRead<EventBody>(rows.flatMap(({ row, key }) => row.kind === 'event' && row.event.more
    ? [{ key, project, path: `/api/design/log?event=${row.event.seq}`, revision: '', active: opened.has(key) }] : []), active);
  const calls = rows.map(({ row, run, key }): ChatToolCallItem => {
    if (row.kind === 'commentary') {
      const text = row.item.text.trimEnd();
      return { key, name: t('설명'), target: text.split('\n')[0], resultDetail: <div className="chat-work-text" data-user>{text}</div>,
        ...(row.item.truncated ? { stats: <small>{t('미리보기 한도 도달')}</small> } : {}) };
    }
    const { event } = row;
    const usage = typeof event.usage === 'string' ? event.usage : '';
    const usageTitle = typeof event.usage_title === 'string' ? event.usage_title : '';
    const text = String(event.text ?? event.message ?? '');
    // The model's own words are already on screen (said lines, thinking rows); its row keeps the usage.
    const target = event.kind === 'model_response' ? '' : text;
    return {
      key, name: String(event.label ?? event.kind ?? ''), target, ...eventState(event, run.events, run.open === true),
      ...(usage ? { stats: <UsageSummary usage={usage} title={usageTitle} /> } : {}),
      resultDetail: <OpenSignal id={key} onOpen={mark}>
        <EventContent read={reads[key]} fallback={text} usageTitle={usageTitle} project={project} />
      </OpenSignal>,
    };
  });
  const open = runs.some(run => run.open === true);
  return {
    count: calls.length,
    calls: open ? [...calls, { key: 'waiting', name: t('다음 이벤트 대기 중'), status: 'running' as const, ...(waiting ? { target: waiting } : {}) }] : calls,
  };
}
