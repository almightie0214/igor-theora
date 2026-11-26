import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import {
  activeDrafts, chatDeleteReason, chatDisplayTitle, cumulativeUsageText,
  formatDraftJson, formatWarnings, parseScopeFolders, registeredDraftGoals,
  resolveSelectedDraft,
} from './model';
import type { ContentsDraft } from './types';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

describe('chatDeleteReason', () => {
  it.each([
    { chat: undefined, want: '' },
    { chat: { running: false }, want: '' },
    { chat: { running: true }, want: '작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.' },
    { chat: { delete_reason: '이 Goal의 모든 Task가 완료되거나 닫힌 뒤 삭제할 수 있습니다.', running: false },
      want: '이 Goal의 모든 Task가 완료되거나 닫힌 뒤 삭제할 수 있습니다.' },
    { chat: { delete_reason: '사용자 사유', running: true }, want: '사용자 사유' },
  ])('resolves delete reason for %j', ({ chat, want }) => {
    expect(chatDeleteReason(chat)).toBe(want);
  });
});

describe('draft selection helpers', () => {
  const drafts: ContentsDraft[] = [
    { id: 'one', title: '첫 초안', revision: 1, ready: false, body: { design: 'a' } },
    { id: 'two', title: '둘째 초안', revision: 2, ready: false, goal_id: 'g-2', body: { design: 'b' } },
    { id: 'three', title: '셋째 초안', revision: 3, ready: true, goal_id: 'g-3', body: { design: 'c' } },
    { id: 'four', title: '넷째 초안', revision: 4, ready: false, goal_id: 'g-2', body: { design: 'd' } },
  ];

  it('filters active drafts to unregistered or ready entries', () => {
    expect(activeDrafts(undefined)).toEqual([]);
    expect(activeDrafts(drafts).map(d => d.id)).toEqual(['one', 'three']);
  });

  it('collects unique registered goal ids in order', () => {
    expect(registeredDraftGoals(undefined)).toEqual([]);
    expect(registeredDraftGoals(drafts)).toEqual(['g-2', 'g-3']);
  });

  it('resolves selected draft or falls back to the first active draft', () => {
    const active = activeDrafts(drafts);
    expect(resolveSelectedDraft(active, 'three')?.id).toBe('three');
    expect(resolveSelectedDraft(active, 'missing')?.id).toBe('one');
    expect(resolveSelectedDraft([], 'one')).toBeUndefined();
  });
});

describe('formatting helpers', () => {
  it.each([
    { input: '', want: [] },
    { input: '\n\n', want: [] },
    { input: '/first\n\n/second\n', want: ['/first', '/second'] },
    { input: 'D:\\repo', want: ['D:\\repo'] },
  ])('parses scope folders for %j', ({ input, want }) => {
    expect(parseScopeFolders(input)).toEqual(want);
  });

  it('formats scope/delete warnings and draft JSON', () => {
    expect(formatWarnings(undefined)).toBe('');
    expect(formatWarnings([])).toBe('');
    expect(formatWarnings([
      { folder: '/a', operation: 'label', error: 'denied' },
      { folder: '/b', operation: 'unlabel', error: 'missing' },
    ])).toBe('/a (label): denied\n/b (unlabel): missing');
    expect(formatDraftJson(undefined)).toBe('');
    expect(JSON.parse(formatDraftJson({ summary: 's', tasks: [] }))).toEqual({ summary: 's', tasks: [] });
  });

  it('formats chat title and cumulative usage', () => {
    expect(chatDisplayTitle(undefined)).toBe('Goal 대화');
    expect(chatDisplayTitle({ project: 'B', title: '직접 제목', goal_seq: 3, goal_title: '목표' })).toBe('직접 제목');
    expect(chatDisplayTitle({ project: 'B', title: '', goal_seq: 3, goal_title: '목표' })).toBe('G-3 · 목표');
    expect(chatDisplayTitle({ project: 'B', title: '', goal_seq: 3, goal_title: '목표' }, [{ id: 'B', prefix: 'WM' }])).toBe('WM-3 · 목표');
    expect(chatDisplayTitle({ project: 'B', goal: 'g', title: 'G-3 · 이전 제목', goal_seq: 3, goal_title: '목표' }, [{ id: 'B', prefix: 'BE' }])).toBe('BE-3 · 목표');
    expect(cumulativeUsageText({ uncached: 1000, cached: 500, output: 250 })).toEqual({
      full: '누적 사용량 · 입력 1.5k (캐시 500) · 출력 250',
      foldLabel: '사용량 · 입력 1.5k (캐시 500) · 출력 250',
    });
  });
});
