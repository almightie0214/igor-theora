import { t } from '../../../app/language';
import type { ChatAttachment } from '../../chat-files/types';
import { isPhotoMime } from '../../chat-files/files';
import type { TimelineItem } from '../timeline';
import type { ChoiceOption, ChoiceQuestion, TranscriptTurn } from './types';

export type LocalTimeParts = {
  readonly day: string;
  readonly clock: string;
};

const pad = (n: number) => String(n).padStart(2, '0');

export function formatTokenCount(n?: number): string {
  const value = n ?? 0;
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1).replace(/\.0$/, '')}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return String(value || 0);
}

export function formatTurnTokens(turn?: { uncached?: number; cached?: number; output?: number }): string {
  const input = (turn?.uncached ?? 0) + (turn?.cached ?? 0);
  return t('입력 {0} (캐시 {1}) · 출력 {2}', formatTokenCount(input), formatTokenCount(turn?.cached), formatTokenCount(turn?.output));
}

export function localTime(at?: string | null): LocalTimeParts | null {
  if (!at || String(at).startsWith('0001')) return null;
  const date = new Date(at);
  if (!Number.isFinite(date.getTime())) return null;
  return {
    day: `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`,
    clock: `${pad(date.getHours())}:${pad(date.getMinutes())}`,
  };
}

export function completedDuration(createdAt?: string | null, answeredAt?: string | null): string {
  if (!localTime(createdAt) || !localTime(answeredAt)) return '';
  const seconds = (Date.parse(answeredAt!) - Date.parse(createdAt!)) / 1000;
  if (!Number.isFinite(seconds) || seconds < 0) return '';
  return ` · ${t('소요 {0}분 {1}초', Math.floor(seconds / 60), Math.floor(seconds % 60))}`;
}

export function reviewText(text: string): string {
  return text
    .replace(/^설계 (?:리뷰|검토) · (\S+) (r\d+)(?=\n|$)/, (_, goal: string, revision: string) =>
      t('설계 검토 · {0} {1}', goal, revision))
    .replace(/^설계 (?:리뷰|검토) (r\d+): 수정 요청 — blocking (\d+), minor (\d+)(?=\n|$)/,
      (_, revision: string, blocking: string, minor: string) =>
        t('설계 검토 {0}: 수정 요청 — blocking {1}, minor {2}', revision, blocking, minor))
    .replace(/^설계 (?:리뷰|검토) (r\d+): PASS \(run (\d+) 재사용\)\./, (_, revision: string, run: string) =>
      t('설계 검토 {0}: PASS (run {1} 재사용).', revision, run))
    .replace(/^설계 (?:리뷰|검토) (r\d+): PASS\./, (_, revision: string) =>
      t('설계 검토 {0}: PASS.', revision))
    .replace(/^설계 (?:리뷰|검토) (r\d+) \(run (\d+)\)/, (_, revision: string, run: string) =>
      t('설계 검토 {0} (run {1})', revision, run));
}

export function reviseRevision(text: string): string {
  return text.match(/^설계 (?:리뷰|검토) (r\d+) \(run \d+\)/m)?.[1] ?? '';
}

export function retroCardText(text: string): string {
  const match = String(text ?? '').match(/^retro 카드 (\S+?)(를 상담하자)?$/);
  if (!match) return text;
  return match[2] ? t('회고 카드 {0}를 상담하자', match[1]) : t('회고 카드 {0}', match[1]);
}

export function choiceAnswerLines(text: string, titles: readonly string[]): string[] {
  const parts: string[] = [];
  let current: string[] = [];
  for (const line of text.split('\n')) {
    if (current.length && titles.some(title => line.startsWith(`${title}: `))) {
      parts.push(current.join('\n'));
      current = [];
    }
    current.push(line);
  }
  parts.push(current.join('\n'));
  return parts;
}

export function orderedChoiceOptions(question: ChoiceQuestion): ChoiceOption[] {
  const recommended = question.options.filter(option => option.id === question.recommended);
  const others = question.options.filter(option => option.id !== question.recommended);
  return [...recommended, ...others];
}

export function answerMetaDetail(turn: TranscriptTurn): string {
  const model = turn.answered_model || t('실제 모델 미측정');
  return `${model}${completedDuration(turn.created_at, turn.answered_at)} · ${formatTurnTokens(turn)}`;
}

export type AnnotatedTimelineItem =
  | { readonly kind: 'news'; readonly key: string; readonly item: Extract<TimelineItem, { kind: 'news' }>; readonly dayDivider?: string }
  | {
    readonly kind: 'turn';
    readonly key: string;
    readonly turn: TranscriptTurn;
    readonly userDayDivider?: string;
    readonly answerDayDivider?: string;
  };

export function annotateTimelineDays(items: readonly TimelineItem[]): AnnotatedTimelineItem[] {
  let lastDay = '';
  const nextDivider = (at?: string | null): string | undefined => {
    const local = localTime(at);
    if (!local || local.day === lastDay) return undefined;
    lastDay = local.day;
    return local.day;
  };
  const result: AnnotatedTimelineItem[] = [];
  for (const item of items) {
    if (item.kind === 'news') {
      result.push({ kind: 'news', key: item.key, item, dayDivider: nextDivider(item.at) });
      continue;
    }
    const turn = item.turn as TranscriptTurn;
    if (turn.delivery === 'cancelled') continue;
    const userDayDivider = nextDivider(turn.created_at);
    const answerDayDivider = nextDivider(turn.answered_at);
    result.push({ kind: 'turn', key: item.key, turn, userDayDivider, answerDayDivider });
  }
  return result;
}

export function collectSentPhotos(turns: readonly TranscriptTurn[]): ChatAttachment[] {
  return turns
    .filter(turn => turn.delivery !== 'cancelled')
    .flatMap(turn => (turn.attachments ?? []).filter(attachment => isPhotoMime(attachment.mime)));
}
