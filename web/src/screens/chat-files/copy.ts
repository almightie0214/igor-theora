import { t } from '../../app/language';
import type { ChatTurn } from './types';

export function isCopyableText(text: string | null | undefined): text is string {
  return typeof text === 'string' && text !== '';
}
export function streamCopyText(items: Iterable<{ kind: string; text: string }>): string {
  const replies = [...items].filter(item => item.kind === 'reply');
  return replies.some(item => item.text !== '') ? replies.map(item => item.text).join('\n\n') : '';
}
export function turnCopyText(turn: ChatTurn | undefined, kind: 'user' | 'answer'): string | null {
  if (!turn || turn.delivery === 'cancelled') return null;
  if (kind === 'user') return ['answer', 'review', 'revise'].includes(turn.kind ?? '') ? null : turn.text ?? null;
  return turn.error ? t(turn.error) : turn.answer ?? null;
}
export function localCopyText(request: { key: string; payload: { text: string } } | undefined, activeKey: string) {
  return request?.key === activeKey ? request.payload.text : null;
}
export type ClipboardWriter = (text: string) => Promise<void>;
export const defaultClipboardWriter: ClipboardWriter = text => {
  if (typeof navigator.clipboard?.writeText !== 'function') throw new Error('navigator.clipboard.writeText');
  return navigator.clipboard.writeText(text);
};
