import { memo, useId, useLayoutEffect, useRef } from 'react';
import type { RefObject } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon } from '../../parts/controls';
import { AnswerSourceView } from '../detail/AnswerSource';
import { clock, stamp } from '../detail/labels';
import type { PendingInput } from '../detail/useTaskDetail';
import { LogExpansion, useExpansion } from './expansion';
import { useLogHeading } from './RunSection';

const PendingRow = memo(function PendingRow({ input, expansion, focusedRef }: {
  input: PendingInput; expansion: LogExpansion; focusedRef: RefObject<number | null>;
}) {
  const [open, toggle] = useExpansion(expansion, `input:${input.id}`), id = useId();
  const kind = input.kind === 'human_answer' ? t('사람 답') : input.kind === 'tell' ? t('지시') : t('입력');
  return <div className="task-log-event" data-expanded={open}>
    <AriaButton className="task-log-line" aria-expanded={open} aria-controls={id} onPress={toggle}
      onFocus={() => { focusedRef.current = input.id; }} onBlur={() => { focusedRef.current = null; }}>
      <time title={stamp(input.at)}><span className="task-log-arrow" data-expanded={open}><Icon name="down" /></span>{clock(input.at)}</time>
      <span className="task-log-chip task-log-chip-other">{t('입력')}</span>
      <span className="task-log-sentence">{t('입력')} {input.id} · {kind}
        {input.kind === 'human_answer' && input.question ? ` · ${t('질문')} #${input.question}` : ''} · {stamp(input.at)}</span>
    </AriaButton>
    {open && <div id={id} className="task-log-body">
      {input.kind === 'human_answer'
        ? <AnswerSourceView body={input.body ?? ''} sourceTurn={input.source_turn} source={input.source} />
        : <pre data-user="">{input.body}</pre>}
    </div>}
  </div>;
});
export function PendingInputs({ inputs, expansion, box }: {
  inputs: readonly PendingInput[]; expansion: LogExpansion; box: RefObject<HTMLDivElement | null>;
}) {
  const focused = useRef<number | null>(null), { section, heading } = useLogHeading(inputs.length > 0);
  useLayoutEffect(() => {
    if (focused.current === null || inputs.some(input => input.id === focused.current)) return;
    focused.current = null;
    if (document.activeElement === document.body) box.current?.focus({ preventScroll: true });
  }, [inputs, box]);
  return inputs.length > 0 && <section ref={section} className="task-log-run" aria-label={t('전달 대기')}>
    <div ref={heading} className="task-log-heading">{t('전달 대기')}</div>
    {inputs.map(input => <PendingRow key={input.id} input={input} expansion={expansion} focusedRef={focused} />)}
  </section>;
}
