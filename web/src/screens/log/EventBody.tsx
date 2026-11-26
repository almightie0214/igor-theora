import { t } from '../../app/language';
import type { TaskRef } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { Callout, Markdown } from '../../parts/surfaces';
import { diffWordRanges, sourceParts } from './format';
import { LogResources, useLogResource } from './resources';
import type { EventBody as Body } from './types';
import { logPath } from './useContinuedRuns';
import './log.css';

export function UsageSummary({ usage, title }: { usage?: string; title?: string }) {
  return usage ? <span className="task-log-usage" title={title || undefined}>{usage}</span> : null;
}
export function UsageDetail({ title }: { title?: string }) {
  return title ? <p className="task-log-usage-detail">{title}</p> : null;
}

function DiffLines({ text }: { text: string }) {
  const lines = text.replace(/\n$/, '').split('\n'), marks = diffWordRanges(lines);
  return <pre data-user>{lines.map((line, i) => {
    const prefix = line.slice(0, 2), chars = [...line.slice(2)], [start, end] = marks[i];
    if (prefix !== '- ' && prefix !== '+ ') return <span key={i}>{line}{'\n'}</span>;
    return <span key={i} className={prefix === '- ' ? 'task-log-del-line' : 'task-log-add-line'}>
      {prefix}{chars.slice(0, start).join('')}<mark>{chars.slice(start, end).join('')}</mark>{chars.slice(end).join('')}{'\n'}
    </span>;
  })}</pre>;
}
function LoadedBody({ body, taskRef, seq }: { body: Body; taskRef: TaskRef; seq: number }) {
  const parsed = sourceParts(body.text), old = sourceParts(body.diff?.old), next = sourceParts(body.diff?.new);
  const cut = body.diff ? old.cut || next.cut : parsed.cut;
  return <>
    {body.diff ? <pre data-user>{body.diff.path}{'\n\n'}
      {[['- ', old.text, 'task-log-del-line'], ['+ ', next.text, 'task-log-add-line']].map(([prefix, text, style]) =>
        text && text.replace(/\n$/, '').split('\n').map((line, i) => <span key={`${prefix}${i}`} className={style}>{prefix}{line}{'\n'}</span>))}
    </pre> : <BodyText body={body} text={parsed.text} taskRef={taskRef} seq={seq} />}
    {cut > 0 && <Callout kind="warning">{t('원문이 {0}자에서 잘렸습니다', cut)}</Callout>}
  </>;
}
function BodyText({ body, text, taskRef, seq }: { body: Body; text: string; taskRef: TaskRef; seq: number }) {
  if (body.diff_lines) return <DiffLines text={text} />;
  return body.format === 'markdown'
    ? <div data-user><Markdown text={text} project={taskRef.project} scope={`log:${taskRef.goal}/${taskRef.task}/${seq}`} /></div>
    : <pre data-user>{text}</pre>;
}
export function EventBody({ cache, taskRef, seq, active, address, usageTitle }: {
  cache: LogResources<Body>; taskRef: TaskRef; seq: number; active: boolean; address: string; usageTitle: string;
}) {
  const read = useLogResource(cache, taskRef.project, `${logPath(taskRef)}?event=${seq}`, active, address);
  return <>
    {read.loading && <p role="status">{t('불러오는 중…')}</p>}
    {read.error && <Callout kind="error">{t('오류: {0}', read.error)}{' '}
      <SmallLabelButton onPress={read.retry}>{t('다시 시도')}</SmallLabelButton></Callout>}
    {read.data && <LoadedBody body={read.data} taskRef={taskRef} seq={seq} />}
    <UsageDetail title={usageTitle} />
  </>;
}
