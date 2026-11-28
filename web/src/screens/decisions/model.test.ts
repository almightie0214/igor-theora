import { describe, expect, it } from 'vitest';
import {
  compareDecisionSeq, decisionChatHref, decisionLinkHref, decisionRowHref,
  decisionRunHref, decisionTotalPages, decisionVerdictLabel, decisionVerdictTone,
  goalFilterOptions, isChatLinkedInHistory, isPositiveSeq, nextDecisionSort,
  sortDecisionRows, tabEntries,
} from './model';
import type { DecisionRow, DecisionView } from './types';

function makeRow(seq: string, extra: Partial<DecisionRow> = {}): DecisionRow {
  return {
    seq, goal: 'G-1', task: 'T-1', goal_title: 'Goal Title', task_title: 'Task Title',
    situation: `상황 ${seq}`, choice: `선택 ${seq}`, verdict: 'ok', at: '2026-10-15T12:00:00Z',
    ...extra,
  };
}

describe('decision verdict labels and tones', () => {
  it.each([
    ['waiting', '대기', 'pending'],
    ['running', '실행 중', 'running'],
    ['ok', '통과', 'done'],
    ['redirect', '변경 요청', 'warn'],
    ['error', '실패', 'blocked'],
    ['unrecorded', '미기록', 'pending'],
    ['answer', '답변', 'done'],
    ['human', '사람 판단 필요', 'warn'],
    ['unknown', '미확인', 'pending'],
  ] as const)('maps %s to %s (%s)', (verdict, label, tone) => {
    expect(decisionVerdictLabel(verdict)).toBe(label);
    expect(decisionVerdictTone(verdict)).toBe(tone);
  });
});

describe('isPositiveSeq', () => {
  it.each([
    ['1', true],
    ['9007199254740993', true],
    ['9223372036854775807', true],
    ['9223372036854775808', false],
    ['0', false],
    ['01', false],
    ['-5', false],
    ['abc', false],
    ['', false],
    [null, false],
    [undefined, false],
  ] as const)('validates %s -> %s', (input, expected) => {
    expect(isPositiveSeq(input)).toBe(expected);
  });
});

describe('BigInt seq comparison and page-local sorting', () => {
  it('distinguishes 64-bit decimal identities above MAX_SAFE_INTEGER', () => {
    expect(compareDecisionSeq('9007199254740993', '9007199254740992')).toBe(1);
    expect(compareDecisionSeq('9007199254740992', '9007199254740993')).toBe(-1);
    expect(compareDecisionSeq('9007199254740993', '9007199254740993')).toBe(0);
    expect(compareDecisionSeq('100', '20')).toBe(1);
  });

  it('sorts rows by every column and cycles three states', () => {
    const rows = [
      makeRow('9007199254740993', { goal: 'b', goal_title: '', task: 't2', task_title: 'B task', situation: 'b', choice: 'y', verdict: 'ok', at: '2026-10-15T12:02:00Z' }),
      makeRow('9007199254740992', { goal: 'a', goal_title: 'A goal', task: 't1', task_title: '', situation: 'a', choice: 'x', verdict: 'error', at: '2026-10-15T12:01:00Z' }),
      makeRow('50', { goal: 'c', goal_title: 'C goal', task: 't3', task_title: 'C task', situation: 'c', choice: 'z', verdict: 'waiting', at: '2026-10-15T12:03:00Z' }),
    ];

    expect(sortDecisionRows(rows).map(r => r.seq)).toEqual(['9007199254740993', '9007199254740992', '50']);
    expect(sortDecisionRows(rows, { column: 'seq', direction: 'ascending' }).map(r => r.seq)).toEqual(['50', '9007199254740992', '9007199254740993']);
    expect(sortDecisionRows(rows, { column: 'seq', direction: 'descending' }).map(r => r.seq)).toEqual(['9007199254740993', '9007199254740992', '50']);
    expect(sortDecisionRows(rows, { column: 'goal', direction: 'ascending' }).map(r => r.seq)).toEqual(['9007199254740992', '9007199254740993', '50']);
    expect(sortDecisionRows(rows, { column: 'task', direction: 'ascending' }).map(r => r.seq)).toEqual(['9007199254740993', '50', '9007199254740992']);
    expect(sortDecisionRows(rows, { column: 'situation', direction: 'descending' }).map(r => r.seq)).toEqual(['50', '9007199254740993', '9007199254740992']);
    expect(sortDecisionRows(rows, { column: 'choice', direction: 'ascending' }).map(r => r.seq)).toEqual(['9007199254740992', '9007199254740993', '50']);
    expect(sortDecisionRows(rows, { column: 'verdict', direction: 'ascending' }).map(r => r.verdict)).toEqual(['waiting', 'error', 'ok']);
    expect(sortDecisionRows(rows, { column: 'at', direction: 'ascending' }).map(r => r.seq)).toEqual(['9007199254740992', '9007199254740993', '50']);

    const first = nextDecisionSort(undefined, 'seq');
    expect(first).toEqual({ column: 'seq', direction: 'ascending' });
    const second = nextDecisionSort(first, 'seq');
    expect(second).toEqual({ column: 'seq', direction: 'descending' });
    expect(nextDecisionSort(second, 'seq')).toBeUndefined();
    expect(nextDecisionSort(second, 'goal')).toEqual({ column: 'goal', direction: 'ascending' });
  });
});

describe('pagination, hrefs, chat deduplication and entry merging', () => {
  it.each([
    [0, 1], [1, 1], [50, 1], [51, 2], [100, 2], [101, 3],
  ])('computes total pages for %i -> %i', (total, pages) => {
    expect(decisionTotalPages(total)).toBe(pages);
  });

  it('builds canonical detail, run, chat and list-row links', () => {
    const ref = { project: 'A', goal: 'G-1', task: 'T-1' };
    expect(decisionRunHref(ref, '9007199254740995')).toBe('/task/G-1/T-1?source=A&run=9007199254740995');
    expect(decisionLinkHref(ref, '52')).toBe('/task/G-1/T-1?source=A&decision=52');
    expect(decisionChatHref('7', 'A')).toBe('/design/7?source=A');
    expect(decisionRowHref(makeRow('51'), 'A', { search: '', page: 1 })).toBe('/task/G-1/T-1?project=A&source=A&from=decisions&decision=51');
    expect(decisionRowHref(makeRow('51'), 'A', { search: 'needle', page: 2 })).toBe('/task/G-1/T-1?project=A&source=A&from=decisions&q=needle&page=2&decision=51');
  });

  it('deduplicates Goal chat link only when the same chat is linked on a human question', () => {
    expect(isChatLinkedInHistory({ task_chat: '', advice: [], questions: [] })).toBe(false);
    expect(isChatLinkedInHistory({
      task_chat: '7',
      advice: [{ run_id: '1', request_id: '1', status: 'human', human_question: { seq: '9', body: '', at: '', chat_id: '7' } }],
      questions: [],
    })).toBe(true);
    expect(isChatLinkedInHistory({
      task_chat: '7',
      advice: [],
      questions: [{ seq: '1', run_id: '1', question: '', context: '', advice: [{ run_id: '2', request_id: '1', status: 'human', human_question: { seq: '9', body: '', at: '', chat_id: '7' } }] }],
    })).toBe(true);
    expect(isChatLinkedInHistory({
      task_chat: '7',
      advice: [],
      questions: [{ seq: '1', run_id: '1', question: '', context: '', advice: [{ run_id: '2', request_id: '1', status: 'human', human_question: { seq: '9', body: '', at: '', chat_id: '8' } }] }],
    })).toBe(false);
  });

  it('appends off-page open decisions without duplicating listed rows', () => {
    const listed = [makeRow('11')];
    const offPage = { ...makeRow('99'), project: 'A', run_id: '1', attempt: 1, round: 1, reason: 'r', response_status: 'unrecorded', question_status: 'unlinked' } as DecisionView;
    const open = new Set(['11', '99', '100']);
    const items = new Map<string, DecisionView | null>([['99', offPage]]);
    const result = tabEntries(listed, open, items);
    expect(result.map(r => r.seq)).toEqual(['11', '99', '100']);
    expect(result[2].verdict).toBe('unrecorded');
    expect(goalFilterOptions(['g', 'other'], 'extra')).toEqual(['g', 'other', 'extra']);
    expect(goalFilterOptions(['g', 'other'], 'g')).toEqual(['g', 'other']);
  });
});
