import { useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { FocusScope, mergeProps, useButton, useFocusManager, useFocusRing, useOverlay } from 'react-aria';
import { Button } from '@astryxdesign/core/Button';
import { t } from '../../app/language';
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
function QueueMessageBody({ turnId, state, children, onAction, isComposing }: QueueMessageProps) {
  const touch = useMedia('(hover: none), (pointer: coarse)');
  const [open, setOpen] = useState(false);
  const [wasWaiting, setWasWaiting] = useState(state.waiting);
  if (wasWaiting !== state.waiting) { setWasWaiting(state.waiting); setOpen(false); }
  const rowRef = useRef<HTMLDivElement>(null);
  const bubbleRef = useRef<HTMLDivElement>(null);
  const focusManager = useFocusManager();
  const actionsId = `chat-queue-actions-${turnId}`;
  const interactive = touch && state.waiting;
  const { buttonProps } = useButton({
    elementType: 'div',
    isDisabled: !interactive,
    onPress: () => { if (interactive) setOpen(value => !value); },
    'aria-label': t('대기 메시지 동작'),
    'aria-expanded': state.always || open,
    'aria-controls': actionsId,
  }, bubbleRef);
  const { focusProps, isFocusVisible } = useFocusRing();
  const bubbleProps = interactive
    ? { ...mergeProps(buttonProps, focusProps), 'data-queue-bubble': '', 'data-focus-visible': isFocusVisible || undefined }
    : {};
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
  return <div ref={rowRef} {...(dismissable ? overlayProps : undefined)} className="chat-queue-row">
    <div ref={bubbleRef} {...bubbleProps} className="chat-queue-bubble">{children}</div>
    {state.waiting && <div id={actionsId} className="chat-queue-actions" role="group" aria-label={t('대기 메시지 동작')}
      data-always={state.always || undefined} hidden={touch && !state.always && !open}>
      <Button variant="ghost" size="sm" label={state.label} isDisabled={state.disabled.toggle} onClick={() => onAction('toggle')} />
      <Button variant="ghost" size="sm" label={t('수정')} isDisabled={state.disabled.edit} onClick={() => onAction('edit')} />
      <Button variant="ghost" size="sm" label={t('취소')} isDisabled={state.disabled.cancel} onClick={() => onAction('cancel')} />
    </div>}
  </div>;
}
export function QueueMessage(props: QueueMessageProps) {
  return <FocusScope><QueueMessageBody key={props.turnId} {...props} /></FocusScope>;
}
