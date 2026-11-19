import { useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { FocusScope, mergeProps, useButton, useFocusManager, useFocusRing, useOverlay } from 'react-aria';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { useMedia } from '../../shell/environment';
import type { ChatTurn, QueueAction, QueueChat } from './types';

export function resolveQueueActionsState(turn: Pick<ChatTurn, 'delivery'>, chat: QueueChat,
  { hasPendingTurn, busy = false, hasAccepted = false }: { hasPendingTurn: boolean; busy?: boolean; hasAccepted?: boolean }) {
  const waiting = turn.delivery === 'queued' || turn.delivery === 'steer';
  const always = turn.delivery === 'queued' && (Boolean(chat.queue_paused) || !hasPendingTurn);
  const locked = busy || hasAccepted || Boolean(chat.registering_turn_id);
  return {
    waiting, always,
    label: turn.delivery === 'steer' ? t('끼어들기 취소') : always ? t('지금 보내기') : t('끼어들기'),
    disabled: { toggle: locked || Boolean(chat.pending_choice), edit: locked || Boolean(chat.pending_choice), cancel: locked },
  };
}
export type QueueActionsState = ReturnType<typeof resolveQueueActionsState>;
export type QueueMessageProps = {
  turnId: number; state: QueueActionsState; children: ReactNode;
  onAction: (action: QueueAction) => void; isComposing?: boolean;
};
function WaitingBubble({ children, expanded, actionsId, onToggle }: {
  children: ReactNode; expanded: boolean; actionsId: string; onToggle: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const { buttonProps } = useButton({ elementType: 'div', onPress: onToggle,
    'aria-label': t('대기 메시지 동작'), 'aria-expanded': expanded, 'aria-controls': actionsId }, ref);
  const { focusProps, isFocusVisible } = useFocusRing();
  return <div ref={ref} {...mergeProps(buttonProps, focusProps)} data-queue-bubble=""
    className="chat-queue-bubble" data-focus-visible={isFocusVisible || undefined}>
    {children}
  </div>;
}
function QueueMessageBody({ turnId, state, children, onAction, isComposing }: QueueMessageProps) {
  const touch = useMedia('(hover: none), (pointer: coarse)');
  const [open, setOpen] = useState(false);
  const [wasWaiting, setWasWaiting] = useState(state.waiting);
  if (wasWaiting !== state.waiting) { setWasWaiting(state.waiting); setOpen(false); }
  const rowRef = useRef<HTMLDivElement>(null);
  const focusManager = useFocusManager();
  const dismissable = touch && state.waiting && open && !state.always;
  const { overlayProps } = useOverlay({
    isOpen: dismissable,
    isDismissable: true, shouldCloseOnBlur: true, isKeyboardDismissDisabled: isComposing,
    shouldCloseOnInteractOutside: element => !rowRef.current?.contains(element),
    onClose: () => {
      const hadFocus = Boolean(rowRef.current?.contains(document.activeElement));
      setOpen(false);
      if (hadFocus) focusManager?.focusFirst({ accept: node => node.hasAttribute('data-queue-bubble') });
    },
  }, rowRef);
  const actionsId = `chat-queue-actions-${turnId}`;
  return <div ref={rowRef} {...(dismissable ? overlayProps : undefined)} className="chat-queue-row">
    {touch && state.waiting
      ? <WaitingBubble expanded={state.always || open} actionsId={actionsId} onToggle={() => setOpen(value => !value)}>
          {children}
        </WaitingBubble>
      : <div className="chat-queue-bubble">{children}</div>}
    {state.waiting && <div id={actionsId} className="chat-queue-actions" role="group" aria-label={t('대기 메시지 동작')}
      data-always={state.always || undefined} hidden={touch && !state.always && !open}>
      <SmallLabelButton isDisabled={state.disabled.toggle} onPress={() => onAction('toggle')}>{state.label}</SmallLabelButton>
      <SmallLabelButton isDisabled={state.disabled.edit} onPress={() => onAction('edit')}>{t('수정')}</SmallLabelButton>
      <SmallLabelButton isDisabled={state.disabled.cancel} onPress={() => onAction('cancel')}>{t('취소')}</SmallLabelButton>
    </div>}
  </div>;
}
export function QueueMessage(props: QueueMessageProps) {
  return <FocusScope><QueueMessageBody key={props.turnId} {...props} /></FocusScope>;
}
