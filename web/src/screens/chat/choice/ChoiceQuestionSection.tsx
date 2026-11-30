import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { Ref } from 'react';
import { createPortal } from 'react-dom';
import { Badge } from '@astryxdesign/core/Badge';
import { RadioList, RadioListItem } from '@astryxdesign/core/RadioList';
import { TextArea } from '@astryxdesign/core/TextArea';
import { t } from '../../../app/language';
import { orderedChoiceOptions } from '../turns/format';
import type { ChoiceQuestion } from '../turns/types';
import { questionHeadingText } from './logic';
import type { ChoiceAnswerDraft } from './types';

function ChoiceOptions({ question, name, answer, locked, onSelectOption, onUpdateNote }: {
  question: ChoiceQuestion;
  name: string;
  answer: ChoiceAnswerDraft | null;
  locked: boolean;
  onSelectOption: (value: string) => void;
  onUpdateNote: (value: string) => void;
}) {
  const selected = answer?.option_id ?? '';
  const slots = useRef(new Map<string, HTMLDivElement>());
  const textarea = useRef<HTMLTextAreaElement>(null);
  // Keep a single portal container: changing a portal's target would remount the editor.
  const [host] = useState(() => document.createElement('div'));
  useLayoutEffect(() => {
    const target = slots.current.get(selected);
    if (!target || host.parentElement === target) return;
    const input = textarea.current;
    const focused = input && document.activeElement === input;
    const selection = input && [input.selectionStart, input.selectionEnd, input.selectionDirection] as const;
    target.append(host);
    if (focused) input.focus({ preventScroll: true });
    if (input && selection) input.setSelectionRange(...selection);
  }, [selected, host]);
  useEffect(() => () => host.remove(), [host]);
  return <>
    <RadioList label={t('답을 선택하세요')} isLabelHidden size="sm" htmlName={name}
      value={selected} onChange={onSelectOption} isDisabled={locked}>
      {orderedChoiceOptions(question).map(option => <RadioListItem key={option.id} value={option.id}
        data-choice-option={option.id} data-choice-option-box={option.id}
        onPointerDown={event => {
          // The new row still receives its click, without blurring the editor before its move.
          if (option.id !== selected && textarea.current === document.activeElement) event.preventDefault();
        }}
        label={<span data-user="">{option.label}</span>}
        description={<><span data-user="">{option.description}</span><div ref={node => {
          if (node) slots.current.set(option.id, node);
          else slots.current.delete(option.id);
        }} /></>}
        endContent={option.id === question.recommended && <Badge label={t('추천')} variant="info" />} />)}
    </RadioList>
    {selected && createPortal(<TextArea label={t('덧붙이기 (선택)')} isLabelHidden size="sm" rows={1}
      ref={textarea} placeholder={t('덧붙이기 (선택)')} data-choice-note=""
      {...{ disabled: locked, isDisabled: locked }} value={answer?.text ?? ''} onChange={onUpdateNote} />, host)}
  </>;
}

export function ChoiceQuestionSection({ index, sourceTurnId, question, answer, shown, locked,
  headRef, onToggle, onSelectOption, onUpdateNote }: {
  index: number;
  sourceTurnId: number;
  question: ChoiceQuestion;
  answer: ChoiceAnswerDraft | null;
  shown: boolean;
  locked: boolean;
  headRef: Ref<HTMLButtonElement>;
  onToggle: () => void;
  onSelectOption: (value: string) => void;
  onUpdateNote: (value: string) => void;
}) {
  return <section data-choice-question={index}>
    <div className="decision-title">
      {index === 0 && <Badge label={t('결정 카드')} variant="warning" />}
      <h3><button type="button" ref={headRef} disabled={locked} aria-expanded={shown} onClick={onToggle}
        data-choice-head="" data-user="">{questionHeadingText(question, answer, shown)}</button></h3>
    </div>
    <div data-choice-fieldset="" hidden={!shown}>
      {question.description && <p className="decision-description" data-user="">{question.description}</p>}
      <ChoiceOptions name={`choice-${sourceTurnId}-${index}`} question={question} answer={answer}
        locked={locked} onSelectOption={onSelectOption} onUpdateNote={onUpdateNote} />
    </div>
  </section>;
}
