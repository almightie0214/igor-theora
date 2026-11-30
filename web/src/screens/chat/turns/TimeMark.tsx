import { ChatSystemMessage } from '@astryxdesign/core/Chat';
import { stamp } from '../../usage/charts/time';
import { localTime } from './format';

export function TimeMark({ at }: { at?: string | null }) {
  const local = localTime(at);
  if (!local || !at) return null;
  return <time dateTime={at} title={stamp(at)}>{local.clock}</time>;
}

export function DateDivider({ day }: { day?: string }) {
  if (!day) return null;
  return <ChatSystemMessage variant="divider">{day}</ChatSystemMessage>;
}
