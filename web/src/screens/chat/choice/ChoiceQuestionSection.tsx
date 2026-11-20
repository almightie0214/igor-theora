import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { Ref, RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Radio, RadioGroup, TextArea, TextField, Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../../app/language';
import { Button, SmallLabelButton } from '../../../parts/controls';
import { orderedChoiceOptions } from '../turns/format';
import type { ChoiceQuestion } from '../turns/types';
import { advanceCopy, questionHeadingText, validChoiceAnswer } from './logic';
import type { ChoiceAnswerDraft } from './types';

function moveNoteNode(
  noteHost: HTMLDivElement,
  target: HTMLDivElement,
  textarea: HTMLTextAreaElement | null,
) {
  const focused = textarea !== null && document.activeElement === textarea;
  const start = textarea?.selectionStart ?? null;
  const end = textarea?.selectionEnd ?? null;
  const direction = textarea?.selectionDirection ?? undefined;
  target.append(noteHost);
  if (focused && textarea) textarea.focus({ preventScroll: true });
  if (textarea && start !== null && end !== null) {
    textarea.setSelectionRange(start, end, direction);
  }
}

function useNoteHost(
  selectedId: string,
  optionNodes: RefObject<Map<string, HTMLDivElement>>,
  textareaRef: RefObject<HTMLTextAreaElement | null>,
) {
  const [noteHost] = useState(() => {
    const element = document.createElement('div');
    element.className = 'chat-choice-note-host';
    return element;
  });

  useLayoutEffect(() => {
    if (!selectedId) {
      noteHost.remove();
      return;
    }
    const target = optionNodes.current.get(selectedId);
    if (!target || noteHost.parentElement === target) return;
    moveNoteNode(noteHost, target, textareaRef.current);
  }, [noteHost, optionNodes, selectedId, textareaRef]);

  useEffect(() => () => { noteHost.remove(); }, [noteHost]);
  return noteHost;
}

function ChoiceNoteInput({ value, locked, textareaRef, onChange }: {
  value: string;
  locked: boolean;
  textareaRef: Ref<HTMLTextAreaElement>;
  onChange: (value: string) => void;
}) {
  return (
    <TextField
      className="chat-choice-note-field"
      aria-label={t('덧붙이기 (선택)')}
      value={value}
      onChange={onChange}
      isDisabled={locked}
    >
      <TextArea
        ref={textareaRef}
        className="chat-choice-note"
        rows={1}
        aria-label={t('덧붙이기 (선택)')}
        placeholder={t('덧붙이기 (선택)')}
        data-choice-note=""
      />
    </TextField>
  );
}

function ChoiceAdvanceButton({ shown, visible, busy, closing, hasRetry, locked, done, canAct, onAdvance }: {
  shown: boolean;
  visible: boolean;
  busy: boolean;
  closing: boolean;
  hasRetry: boolean;
  locked: boolean;
  done: boolean;
  canAct: boolean;
  onAdvance: () => void;
}) {
  const advance = advanceCopy({ busy, retry: hasRetry, done });
  const disabled = busy || closing || (!done && locked) || (done && !canAct);
  return (
    <div className="chat-choice-next" data-choice-next="" hidden={!shown || !visible}>
      <TooltipTrigger delay={300} closeDelay={0}>
        <SmallLabelButton
          className="chat-choice-advance"
          variant={done ? 'primary' : 'secondary'}
          isDisabled={disabled}
          aria-label={advance.title}
          data-choice-advance=""
          onPress={onAdvance}
        >
          {advance.label}
        </SmallLabelButton>
        <Tooltip className="control-tooltip" placement="top" offset={6}>
          {advance.title}
        </Tooltip>
      </TooltipTrigger>
    </div>
  );
}

export type ChoiceQuestionSectionProps = {
  readonly index: number;
  readonly sourceTurnId: number;
  readonly question: ChoiceQuestion;
  readonly answer: ChoiceAnswerDraft | null;
  readonly shown: boolean;
  readonly locked: boolean;
  readonly busy: boolean;
  readonly closing: boolean;
  readonly hasRetry: boolean;
  readonly done: boolean;
  readonly canAct: boolean;
  readonly headRef: (node: HTMLButtonElement | null) => void;
  readonly onToggle: () => void;
  readonly onSelectOption: (optionId: string) => void;
  readonly onUpdateNote: (text: string) => void;
  readonly onAdvance: () => void;
};

export function ChoiceQuestionSection({
  index, sourceTurnId, question, answer, shown, locked, busy, closing, hasRetry, done, canAct,
  headRef, onToggle, onSelectOption, onUpdateNote, onAdvance,
}: ChoiceQuestionSectionProps) {
  const options = useMemo(() => orderedChoiceOptions(question), [question]);
  const selectedId = answer?.option_id ?? '';
  const optionNodes = useRef(new Map<string, HTMLDivElement>());
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const noteHost = useNoteHost(selectedId, optionNodes, textareaRef);
  const heading = questionHeadingText(question, answer, shown);

  return (
    <section className="chat-choice-question" data-choice-question={index}>
      <h3>
        <Button
          ref={headRef}
          className="chat-choice-head"
          aria-expanded={shown}
          isDisabled={locked}
          data-choice-head=""
          onPress={onToggle}
        >
          <span data-user="">{heading}</span>
        </Button>
      </h3>
      <fieldset className="chat-choice-fieldset" data-choice-fieldset="" hidden={!shown}>
        <legend className="chat-choice-legend">{t('답을 선택하세요')}</legend>
        {question.description && <p className="chat-choice-description" data-user="">{question.description}</p>}
        <RadioGroup
          className="chat-choice-options"
          name={`choice-${sourceTurnId}-${index}`}
          value={selectedId || null}
          onChange={onSelectOption}
          isDisabled={locked}
          aria-label={t('답을 선택하세요')}
        >
          {options.map(option => (
            <div
              key={option.id}
              className="chat-choice-option"
              data-choice-option-box={option.id}
              ref={node => {
                if (node) optionNodes.current.set(option.id, node);
                else optionNodes.current.delete(option.id);
              }}
            >
              <Radio value={option.id} className="chat-choice-radio" data-choice-option={option.id}>
                <span className="chat-choice-radio-ring" aria-hidden="true" />
                <strong data-user="">{option.label}</strong>
                {option.id === question.recommended && <small className="chat-recommended">{t('추천')}</small>}
                {option.description && <span className="chat-choice-option-desc" data-user="">{option.description}</span>}
              </Radio>
            </div>
          ))}
        </RadioGroup>
        {selectedId && createPortal(
          <ChoiceNoteInput
            value={answer?.text ?? ''}
            locked={locked}
            textareaRef={textareaRef}
            onChange={onUpdateNote}
          />,
          noteHost,
        )}
        <ChoiceAdvanceButton
          shown={shown}
          visible={validChoiceAnswer(answer)}
          busy={busy}
          closing={closing}
          hasRetry={hasRetry}
          locked={locked}
          done={done}
          canAct={canAct}
          onAdvance={onAdvance}
        />
      </fieldset>
    </section>
  );
}
