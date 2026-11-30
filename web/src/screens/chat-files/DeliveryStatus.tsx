import { useRef, useState } from 'react';
import type { RefObject } from 'react';
import { mergeProps, useFocusable, useFocusRing, usePress } from 'react-aria';
import { Dialog, Popover, Tooltip, TooltipTrigger } from 'react-aria-components';
import { CheckCheck, LoaderCircle } from 'lucide-react';
import { t } from '../../app/language';
import { useMedia } from '../../shell/environment';
import type { ChatTurn } from './types';

export function resolveDeliveryStatus(turn: Pick<ChatTurn, 'delivery'>, applied = false) {
  const delivery = turn.delivery ?? '';
  if (['queued', 'steer', 'cancelled'].includes(delivery)) return null;
  if (['done', 'steered'].includes(delivery) || applied) return 'applied';
  return ['ready', 'running'].includes(delivery) ? 'applying' : null;
}
type Status = 'applied' | 'applying';
function StatusTrigger({ triggerRef, status, label, onPress }: {
  triggerRef: RefObject<HTMLSpanElement | null>; status: Status; label: string; onPress: (pointer: string) => void;
}) {
  const { focusableProps } = useFocusable({}, triggerRef);
  const { pressProps } = usePress({ ref: triggerRef, onPress: event => onPress(event.pointerType) });
  const { focusProps, isFocusVisible } = useFocusRing();
  return <span {...mergeProps(focusableProps, pressProps, focusProps)} ref={triggerRef}
    role="img" tabIndex={0} aria-label={label} className="chat-delivery-icon" data-focus-visible={isFocusVisible || undefined}>
    {status === 'applying' ? <LoaderCircle size={14} className="chat-spin" aria-hidden /> : <CheckCheck size={14} aria-hidden />}
  </span>;
}
function StatusBadge({ status }: { status: Status }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  const touch = useMedia('(hover: none), (pointer: coarse)');
  const label = status === 'applying' ? t('반영 중') : t('반영됨');
  return <>
    <TooltipTrigger delay={300} closeDelay={0} isDisabled={open}>
      <StatusTrigger triggerRef={ref} status={status} label={label}
        onPress={pointer => { if (pointer === 'touch' || touch) setOpen(value => !value); }} />
      <Tooltip className="control-tooltip" placement="top" offset={6}>{label}</Tooltip>
    </TooltipTrigger>
    <Popover triggerRef={ref} isOpen={open} onOpenChange={setOpen} className="control-tooltip" placement="top" offset={6}>
      <Dialog aria-label={label}>{label}</Dialog>
    </Popover>
  </>;
}
export function DeliveryStatusIcon({ status }: { status: Status | null }) {
  return status ? <StatusBadge status={status} /> : null;
}
