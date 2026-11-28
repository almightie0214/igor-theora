import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import type { TimelineItem } from '../timeline';
import {
  annotateTimelineDays, answerMetaDetail, choiceAnswerLines, collectSentPhotos,
  completedDuration, formatTokenCount, formatTurnTokens, localTime,
  orderedChoiceOptions, retroCardText, reviewText, reviseRevision,
} from './format';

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

it.each([
    [undefined, '0'],
    [0, '0'],
    [999, '999'],
    [1000, '1.0k'],
    [1540, '1.5k'],
    [1_000_000, '1M'],
    [1_250_000, '1.3M'],
  ])('formats token count %s -> %s', (value, expected) => {
    expect(formatTokenCount(value)).toBe(expected);
  });

  it('formats turn tokens and answer meta detail including unmeasured model', () => {
    expect(formatTurnTokens({ uncached: 400, cached: 600, output: 1200 })).toBe('입력 1.0k (캐시 600) · 출력 1.2k');
    expect(answerMetaDetail({
      id: 1,
      answered_model: 'codex/gpt-5',
      created_at: '2026-10-17T01:00:00Z',
      answered_at: '2026-10-17T01:02:05Z',
      uncached: 500,
      cached: 500,
      output: 200,
    })).toBe('codex/gpt-5 · 소요 2분 5초 · 입력 1.0k (캐시 500) · 출력 200');
    expect(answerMetaDetail({ id: 2, uncached: 0, cached: 0, output: 0 }))
      .toBe('실제 모델 미측정 · 입력 0 (캐시 0) · 출력 0');
  });

  it('handles valid, zero-year, invalid, and negative timestamps', () => {
    expect(localTime(undefined)).toBeNull();
    expect(localTime('0001-01-01T00:00:00Z')).toBeNull();
    expect(localTime('not-a-date')).toBeNull();
    const parts = localTime('2026-10-17T01:05:00Z');
    expect(parts?.day).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    expect(parts?.clock).toMatch(/^\d{2}:\d{2}$/);
    expect(completedDuration('2026-10-17T01:05:00Z', '2026-10-17T01:04:00Z')).toBe('');
    expect(completedDuration('0001-01-01T00:00:00Z', '2026-10-17T01:04:00Z')).toBe('');
    expect(completedDuration('2026-10-17T01:00:00Z', '2026-10-17T01:01:30Z')).toBe(' · 소요 1분 30초');
  });

  it.each([
    ['goal heading body', '설계 리뷰 · goal-a r2\n본문', '설계 검토 · goal-a r2\n본문'],
    ['already normalized review request', '설계 검토 r3: 수정 요청 — blocking 2, minor 1\n상세', '설계 검토 r3: 수정 요청 — blocking 2, minor 1\n상세'],
    ['reused pass', '설계 리뷰 r4: PASS (run 99 재사용).', '설계 검토 r4: PASS (run 99 재사용).'],
    ['plain pass', '설계 리뷰 r5: PASS.', '설계 검토 r5: PASS.'],
    ['run reference', '설계 리뷰 r6 (run 12)', '설계 검토 r6 (run 12)'],
    ['ordinary text', '일반 문장', '일반 문장'],
  ])('normalizes review text %s', (_label, input, expected) => {
    expect(reviewText(input)).toBe(expected);
  });

  it('extracts revise revision and formats retro card text', () => {
    expect(reviseRevision('머리\n설계 리뷰 r7 (run 88)\n내용')).toBe('r7');
    expect(reviseRevision('설계 검토 r2 (run 3)')).toBe('r2');
    expect(reviseRevision('없음')).toBe('');
    expect(retroCardText('retro 카드 c-12')).toBe('회고 카드 c-12');
    expect(retroCardText('retro 카드 c-12를 상담하자')).toBe('회고 카드 c-12를 상담하자');
    expect(retroCardText('일반 메시지')).toBe('일반 메시지');
  });

  it('splits decision answer lines per question and orders recommended option first', () => {
    const text = '범위: A안 — 이유 첫줄\n  이유 둘째줄\n배포: 지금';
    expect(choiceAnswerLines(text, ['범위', '배포'])).toEqual([
      '범위: A안 — 이유 첫줄\n  이유 둘째줄',
      '배포: 지금',
    ]);
    expect(orderedChoiceOptions({
      title: '등록할까요?',
      recommended: 'go',
      options: [{ id: 'later', label: '아직' }, { id: 'go', label: '등록' }],
    }).map(option => option.id)).toEqual(['go', 'later']);
  });

  it('annotates date dividers once per local day, filters cancelled turns, and collects sent photos', () => {
    const day1a = '2026-06-10T03:00:00Z';
    const day1b = '2026-06-10T04:00:00Z';
    const day2 = '2026-06-12T03:00:00Z';
    const items: TimelineItem[] = [
      { kind: 'turn', key: 'turn:1', at: day1a, turn: { id: 1, created_at: day1a, answered_at: day1b, delivery: 'done' } },
      { kind: 'turn', key: 'turn:2', at: day1b, turn: { id: 2, created_at: day1b, delivery: 'cancelled' } },
      { kind: 'news', key: 'news:1', at: day1b, news: { key: 'n1', at: day1b, text: 'T-1 · 완료', href: '/task/g/t' } },
      { kind: 'turn', key: 'turn:3', at: day2, turn: { id: 3, created_at: day2, delivery: 'done' } },
    ];
    const annotated = annotateTimelineDays(items);
    expect(annotated.map(entry => entry.key)).toEqual(['turn:1', 'news:1', 'turn:3']);
    expect(annotated[0].kind === 'turn' && annotated[0].userDayDivider).toBe(localTime(day1a)!.day);
    expect(annotated[0].kind === 'turn' && annotated[0].answerDayDivider).toBeUndefined();
    expect(annotated[1].kind === 'news' && annotated[1].dayDivider).toBeUndefined();
    expect(annotated[2].kind === 'turn' && annotated[2].userDayDivider).toBe(localTime(day2)!.day);

    const photos = collectSentPhotos([
      {
        id: 1,
        delivery: 'done',
        attachments: [
          { id: 10, name: 'a.png', mime: 'image/png', size: 100 },
          { id: 11, name: 'doc.txt', mime: 'text/plain', size: 50 },
        ],
      },
      {
        id: 2,
        delivery: 'cancelled',
        attachments: [{ id: 12, name: 'skip.jpg', mime: 'image/jpeg', size: 100 }],
      },
      {
        id: 3,
        delivery: 'done',
        attachments: [{ id: 13, name: 'b.jpg', mime: 'image/jpeg', size: 200 }],
      },
    ]);
    expect(photos.map(photo => photo.id)).toEqual([10, 13]);
  });
