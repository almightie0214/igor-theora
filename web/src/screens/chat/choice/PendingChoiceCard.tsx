import { useCallback, useLayoutEffect, useRef } from 'react';
import type { KeyboardEvent } from 'react';
import { t } from '../../../app/language';
import { IconButton } from '../../../parts/controls';
import { ChoiceQuestionSection } from './ChoiceQuestionSection';
import { choiceStatusText } from './logic';
import type { PendingChoiceCardProps } from './types';
import { useChoiceController } from './useChoiceController';
import './choice.css';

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
  const cardRef = useRef<HTMLElement | null>(null);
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
  const showFoot = Boolean(statusText || controller.error);

  return (
    <section
      ref={cardRef}
      className="chat-choice chat-choice-pending"
      data-choice={turn.id}
      data-choice-kind={decision.kind || undefined}
      aria-label={t('결정 질문')}
      onKeyDownCapture={handleKeyDownCapture}
    >
      <IconButton
        className="chat-choice-close"
        size="small"
        icon="x"
        label={t('결정 카드 닫기')}
        isDisabled={!controller.canAct || controller.busy || controller.closing}
        data-choice-close=""
        onPress={() => { void controller.closeCard(); }}
      />
      <div className="chat-choice-questions">
        {decision.questions.map((question, index) => (
          <ChoiceQuestionSection
            key={index}
            index={index}
            sourceTurnId={turn.id}
            question={question}
            answer={controller.answers[index] ?? null}
            shown={controller.open === index}
            locked={controller.locked}
            busy={controller.busy}
            closing={controller.closing}
            hasRetry={Boolean(controller.retry)}
            done={controller.done}
            canAct={controller.canAct}
            headRef={node => {
              if (node) headRefs.current.set(index, node);
              else headRefs.current.delete(index);
            }}
            onToggle={() => controller.toggleQuestion(index)}
            onSelectOption={optionId => controller.selectOption(index, optionId)}
            onUpdateNote={text => controller.updateNote(index, text)}
            onAdvance={() => controller.advance(index)}
          />
        ))}
      </div>
      {showFoot && (
        <div className="chat-choice-foot">
          {statusText && (
            <small className="chat-choice-status" role="status" data-choice-status="">
              {statusText}
            </small>
          )}
          {controller.error && (
            <p className="chat-choice-error" role="alert" data-choice-error="">
              {controller.error}
            </p>
          )}
        </div>
      )}
    </section>
  );
}

export function PendingChoiceCard(props: PendingChoiceCardProps) {
  const key = `${props.project}:${props.chatId ?? 0}:${props.turn.id}`;
  return <ChoiceCardBody key={key} {...props} />;
}
