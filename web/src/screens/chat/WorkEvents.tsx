import { useState } from 'react';
import { t } from '../../app/language';
import type { LogEvent } from '../../data';
import { Callout, Markdown } from '../../parts/surfaces';
import { useRead } from '../workspace/useRead';
import type { ReadState } from '../workspace/types';

type EventBody = { text: string; format?: string };
function EventContent({ read, fallback }: { read?: ReadState<EventBody>; fallback: string }) {
  const body = read?.data?.text ?? fallback;
  return <>
    {read?.phase === 'loading' && <p role="status">{t('불러오는 중…')}</p>}
    {read?.error && <Callout kind="error">{read.error}</Callout>}
    {read?.data?.format === 'markdown' ? <Markdown text={body} /> : <pre data-user>{body}</pre>}
  </>;
}
function WorkEvent({ event, project, active }: { event: LogEvent; project: string; active: boolean }) {
  const [open, setOpen] = useState(false);
  const key = String(event.seq);
  const reads = useRead<EventBody>(event.more ? [{ key, project, path: `/api/log/theora-designer/designer?event=${event.seq}`, revision: '' }] : [], active && open);
  const read = reads[key];
  if (event.design_stream) return null;
  return <details onToggle={event => setOpen(event.currentTarget.open)}>
    <summary><time data-user>{String(event.at ?? '')}</time> <span data-user>{String(event.label ?? event.kind ?? '')} · {String(event.text ?? '')}</span></summary>
    <EventContent read={read} fallback={String(event.text ?? '')} />
  </details>;
}
export function WorkEvents({ project, events, active }: { project: string; events: readonly LogEvent[]; active: boolean }) {
  return <>{events.map(event => <WorkEvent key={event.seq} event={event} project={project} active={active} />)}</>;
}
