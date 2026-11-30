import { useCallback, useLayoutEffect, useRef } from 'react';
import type { KeyboardEvent } from 'react';
import { t } from '../../../app/language';
import { Button } from '@astryxdesign/core/Button';
import { DecisionSurface } from './DecisionSurface';
import { ChoiceQuestionSection } from './ChoiceQuestionSection';
import { advanceCopy, choiceStatusText, validChoiceAnswer } from './logic';
import type { PendingChoiceCardProps } from './types';
import { useChoiceController } from './useChoiceController';

function isComposingKey(event: KeyboardEvent<HTMLElement>): boolean {
  const native = event.nativeEvent as globalThis.KeyboardEvent & { isComposing?: boolean };
  return Boolean(native.isComposing || event.keyCode === 229);
}

function questionIndexFromTarget(target: EventTarget | null): number {
  if (!(target instanceof Element)) return -1;
  const section = target.closest<HTMLElement>('[data-choice-question]');
  if (!section) return -1;
  const parsed = Number(section.dataset.choiceQuestion);
  return Number.isFinite(parsed) ? parsed : -1;
}

function ChoiceCardBody({ chatId, turn, decision, project }: PendingChoiceCardProps) {
  const cardRef = useRef<HTMLDivElement | null>(null);
  const headRefs = useRef(new Map<number, HTMLButtonElement>());
  const pendingFocusRef = useRef<number | null>(null);

  const onFocusQuestion = useCallback((index: number) => {
    pendingFocusRef.current = index;
  }, []);

  const controller = useChoiceController({
    chatId,
    sourceTurnId: turn.id,
    project,
    decision,
    cardRef,
    onFocusQuestion,
  });

  useLayoutEffect(() => {
    if (pendingFocusRef.current === controller.open) {
      headRefs.current.get(controller.open)?.focus();
      pendingFocusRef.current = null;
    }
  }, [controller.open]);

  const handleKeyDownCapture = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== 'Enter' || !event.ctrlKey || isComposingKey(event)) return;
    event.preventDefault();
    event.stopPropagation();
    controller.advance(questionIndexFromTarget(event.target));
  };

  const statusText = choiceStatusText({
    closing: controller.closing,
    busy: controller.busy,
    retry: Boolean(controller.retry),
  });
  const advance = advanceCopy({ busy: controller.busy, retry: Boolean(controller.retry), done: controller.done });
  const closeDisabled = !controller.canAct || controller.busy || controller.closing;
  const advanceDisabled = controller.done ? closeDisabled : controller.locked;

  return (
    <DecisionSurface ref={cardRef} turnId={turn.id} kind={decision.kind} onKeyDownCapture={handleKeyDownCapture}>
      {decision.questions.map((question, index) => (
        <ChoiceQuestionSection
          key={index}
          index={index}
          sourceTurnId={turn.id}
          question={question}
          answer={controller.answers[index] ?? null}
          shown={controller.open === index}
          locked={controller.locked}
          headRef={node => {
            if (node) headRefs.current.set(index, node);
            else headRefs.current.delete(index);
          }}
          onToggle={() => controller.toggleQuestion(index)}
          onSelectOption={optionId => controller.selectOption(index, optionId)}
          onUpdateNote={text => controller.updateNote(index, text)}
        />
      ))}
      <div className="decision-actions" data-choice-next="">
        {validChoiceAnswer(controller.answers[controller.open]) && <Button variant="primary" size="sm"
          label={advance.label} aria-label={advance.title} tooltip={advance.title} data-choice-advance=""
          {...{ disabled: advanceDisabled, isDisabled: advanceDisabled }} onClick={() => controller.advance(controller.open)} />}
        <Button variant="ghost" size="sm" label={t('결정 카드 닫기')} data-choice-close=""
          {...{ disabled: closeDisabled, isDisabled: closeDisabled }} onClick={() => { void controller.closeCard(); }} />
      </div>
      {statusText && <small role="status" aria-label={t('결정 카드')} data-choice-status="">{statusText}</small>}
      {controller.error && <p role="alert" data-choice-error="">{controller.error}</p>}
    </DecisionSurface>
  );
}

export function PendingChoiceCard(props: PendingChoiceCardProps) {
  const key = `${props.project}:${props.chatId ?? 0}:${props.turn.id}`;
  return <ChoiceCardBody key={key} {...props} />;
}
