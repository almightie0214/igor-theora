import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { deferred } from '../../data/test-helpers';
import {
  applyDetailLanguage, createDetailDataFixture, makeTaskDetail, mountTaskDetail, setMediaMatch,
} from '../detail/detail-test-fixture';
import type { TargetReply } from '../detail/detail-test-fixture';
import { resolveDetailTabs } from '../detail/tabs';
import type { DecisionAdvice, DecisionHumanQuestion, DecisionView } from './types';

const originalLanguage = { langCode, languages, t };
let restoreMedia: (() => void) | undefined;

function makeDecision(seq = '9007199254740993', project = 'A', task = 'T-1', extra: Partial<DecisionView> = {}): DecisionView {
  return {
    project, seq, goal: 'G-1', task,
    goal_title: 'Alpha Goal G-1', task_title: `${project} G-1/${task} title`,
    situation: '상황 <script>unsafe</script>\n전문',
    choice: '선택 & 원문',
    reason: '근거\n끝까지 읽기',
    paths: ['cmd/a', 'cmd/b'],
    verdict: 'redirect',
    at: '2026-10-15T12:00:00Z',
    run_id: '9007199254740995',
    parent_run: '2',
    attempt: 2,
    round: 3,
    lane: true,
    advice: [{
      run_id: '9', request_id: seq, status: 'redirect',
      instruction: '판정 원문\n지시 전체', result: '',
      started_at: '2026-10-15T12:00:00Z', finished_at: '2026-10-15T12:01:00Z',
    }],
    response_status: 'unrecorded',
    question_status: 'unlinked',
    task_chat: '7',
    responses: [],
    questions: [],
    ...extra,
  };
}

function listKey(project = 'A', page = 1, task = 'T-1') {
  return `/api/decisions?project=${project}&goal=G-1&task=${task}&page=${page}`;
}

function detailKey(seq: string, project = 'A') {
  return `/api/decision/${seq}?project=${project}`;
}

function pageBody(entries: readonly DecisionView[], project = 'A', page = 1, total = entries.length) {
  return { project, rows: entries, total, page, goal_options: ['G-1'] };
}

function decisionReads(calls: readonly { path: string; method: string }[]) {
  return calls.filter(call => call.path.startsWith('/api/decision'));
}

function makeHistoryDecision(base: DecisionView): { item: DecisionView; human: DecisionHumanQuestion } {
  const longText = '권한 경계 ' + '사람 판단의 긴 원문 '.repeat(80);
  const human: DecisionHumanQuestion = {
    seq: '9007199254741101',
    body: `{"human_question":{"request_id":9007199254741081,"verdict":"human","summary":"사람 선택 필요 <b>원문</b>","instruction":"사람에게 확인","reason":"${longText}"}}`,
    at: base.at,
    chat_id: '7',
    turn_id: '9007199254741103',
    answers: [
      { input_id: '9007199254741105', source_turn: '9007199254741107', body: 'A 유지\n사람 답 <img src=x>', at: base.at },
      { input_id: '9007199254741109', source_turn: '9007199254741111', body: '추가 답 & 원문', at: base.at },
    ],
  };
  const makeAdvice = (run_id: string, request_id: string, status: string, instruction: string, h?: DecisionHumanQuestion): DecisionAdvice => ({
    run_id, request_id, status,
    run_status: status === 'running' ? 'running' : status === 'error' ? 'failed' : 'succeeded',
    instruction: status === 'error' ? '' : instruction,
    result: h ? h.body.slice('{"human_question":'.length, -1)
      : status === 'running' ? ''
        : status === 'error' ? `{"request_id":${request_id},"error":"${instruction}"}`
          : `{"request_id":${request_id},"verdict":"${status}","summary":"판정 전문","instruction":"${instruction}","reason":"판정 근거"}`,
    started_at: base.at,
    finished_at: status === 'running' ? '' : base.at,
    ...(h ? { human_question: h } : {}),
  });
  const item: DecisionView = {
    ...base,
    lane: false,
    parent_run: '',
    source_decision: '3',
    source_input: '9007199254741001',
    response_status: 'recorded',
    question_status: 'linked',
    responses: [
      { seq: '9007199254741121', run_id: '9007199254741123', at: base.at, situation: '첫 응답 상황', choice: '지시 수용', reason: '첫 응답 이유', source_input: human.answers![0].input_id },
      { seq: '9007199254741125', run_id: '9007199254741127', at: base.at, situation: '두 번째 응답 상황', choice: '일부 거절', reason: '두 번째 근거\n모두 읽기' },
    ],
    questions: [
      { seq: '9007199254741081', run_id: base.run_id, question: `명시 질문\nD${base.seq}`, context: '질문 맥락 <script>bad()</script>', advice: [makeAdvice('103', '9007199254741081', 'error', '판정 실패'), makeAdvice('105', '9007199254741081', 'human', '사람에게 확인', human)] },
      { seq: '9007199254741083', run_id: base.run_id, question: '두 번째 질문', context: '후속 맥락', advice: [makeAdvice('107', '9007199254741083', 'answer', '검토자 답 원문')] },
      { seq: '9007199254741085', run_id: base.run_id, question: '진행 질문', context: '', advice: [makeAdvice('109', '9007199254741085', 'running', '')] },
      { seq: '9007199254741087', run_id: base.run_id, question: '미판정 질문', context: '', advice: [] },
      { seq: '9007199254741089', run_id: base.run_id, question: '답 대기 질문', context: '사람 답을 기다림', advice: [makeAdvice('111', '9007199254741089', 'human', '추가 판단 요청', { ...human, seq: '9007199254741113', body: '{"human_question":{"request_id":9007199254741089,"verdict":"human","summary":"추가 판단","instruction":"추가 판단 요청","reason":"사람 소유"}}', chat_id: '', turn_id: '', answers: [] })] },
    ],
  };
  return { item, human };
}

beforeEach(() => {
  applyDetailLanguage('ko');
  restoreMedia = setMediaMatch(() => false);
});

afterEach(() => {
  restoreMedia?.();
  restoreMedia = undefined;
  applyLanguage(originalLanguage);
});

it('registers the decision tab slot, defers reads until selected, expands with keyboard, renders untrusted text safely and copies panel text without touching draft', async () => {
  expect(resolveDetailTabs().decision).toBeTypeOf('function');
  const d = makeDecision();
  const verdictRows = ([
    ['waiting', '대기'], ['running', '실행 중'], ['ok', '통과'], ['error', '실패'], ['unrecorded', '미기록'],
  ] as const).map(([verdict, label], index) => ({ row: makeDecision(String(index + 20), 'A', 'T-1', { verdict }), label }));
  const data = createDetailDataFixture({
    responses: {
      [listKey()]: { kind: 'ok', body: pageBody([d, ...verdictRows.map(v => v.row)]) },
      [detailKey(d.seq)]: { kind: 'ok', body: d },
    },
  });
  const { user, copied } = mountTaskDetail(data, { path: '/task/G-1/T-1?source=A' });
  await screen.findByText('A G-1/T-1 title');
  expect(decisionReads(data.calls)).toHaveLength(0);

  // Preserve compose draft across tab switching.
  await user.click(screen.getByRole('button', { name: '답변 · 지시' }));
  const compose = screen.getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
  fireEvent.change(compose, { target: { value: '지시 초안' } });
  compose.setSelectionRange(2, 4);

  // Keyboard navigation to 결정 tab triggers a single list read.
  screen.getByRole('tab', { name: '개요' }).focus();
  await user.keyboard('{ArrowRight}');
  expect(screen.getByRole('tab', { name: '결정' }).getAttribute('aria-selected')).toBe('true');
  const panel = screen.getByRole('tabpanel', { name: '결정' });
  await within(panel).findByRole('button', { name: new RegExp(`D${d.seq}`) });
  expect(decisionReads(data.calls)).toHaveLength(1);
  for (const { row, label } of verdictRows) {
    expect(within(panel).getByRole('button', { name: new RegExp(`D${row.seq}`) }).textContent).toContain(label);
  }

  // Switching away and back does not re-fetch a clean tab.
  await user.click(screen.getByRole('tab', { name: '로그' }));
  await user.click(screen.getByRole('tab', { name: '결정' }));
  expect(decisionReads(data.calls)).toHaveLength(1);

  // Expand by click, collapse with Enter, re-expand with Space.
  const head = within(panel).getByRole('button', { name: new RegExp(`D${d.seq}`) });
  await user.click(head);
  await within(panel).findByText(/끝까지 읽기/);
  expect(head.getAttribute('aria-expanded')).toBe('true');
  head.focus();
  await user.keyboard('{Enter}');
  expect(head.getAttribute('aria-expanded')).toBe('false');
  await user.keyboard(' ');
  expect(head.getAttribute('aria-expanded')).toBe('true');

  for (const expected of [d.situation, d.choice, d.reason, 'cmd/a\ncmd/b', '판정 원문\n지시 전체', '시도 2 · 검토 3회차', 'lane', '미기록', '연결 없음']) {
    expect(panel.textContent).toContain(expected);
  }
  expect(panel.querySelector('script')).toBeNull();
  const chatLink = within(panel).getByRole<HTMLAnchorElement>('link', { name: 'Goal 대화' });
  expect(new URL(chatLink.href).pathname).toBe('/design/7');
  expect(new URL(chatLink.href).searchParams.get('source')).toBe('A');
  const runLink = within(panel).getByRole<HTMLAnchorElement>('link', { name: `run ${d.run_id}` });
  expect(new URL(runLink.href).pathname).toBe('/task/G-1/T-1');
  expect(new URL(runLink.href).searchParams.get('run')).toBe(d.run_id);
  expect(new URL(runLink.href).searchParams.get('source')).toBe('A');

  // Panel copy button copies the Decision tab text, and compose draft stays intact.
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(copied[0]).toContain('끝까지 읽기');
  expect(copied[0]).toContain(d.choice);
  expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(compose);
  expect(compose.value).toBe('지시 초안');
  expect([compose.selectionStart, compose.selectionEnd]).toEqual([2, 4]);
  expect(data.calls.filter(call => call.method !== 'GET')).toHaveLength(0);
});

it('renders full decision history (responses, questions, human answers), deduplicates Goal chat, keeps DOM/focus on unshifted advice, and falls back focus when a link disappears', async () => {
  const base = makeDecision();
  const { item: history, human } = makeHistoryDecision(base);
  const unshifted: DecisionView = {
    ...history,
    questions: history.questions!.map((question, index) => index === 0 ? {
      ...question,
      advice: [{ run_id: '102', request_id: '9007199254741081', status: 'error', instruction: '', result: '{"error":"앞선 실패"}', started_at: base.at, finished_at: base.at }, ...(question.advice ?? [])],
    } : question),
  };
  const noDisplay: DecisionView = {
    ...unshifted,
    questions: unshifted.questions!.map((question, index) => index === 0 ? {
      ...question,
      advice: question.advice!.map(a => a.human_question ? { ...a, human_question: { ...a.human_question, chat_id: undefined, turn_id: undefined } } : a),
    } : question),
  };

  const responses: Record<string, TargetReply | readonly TargetReply[]> = {
    [listKey()]: { kind: 'ok', body: pageBody([history]) },
    [detailKey(base.seq)]: [
      { kind: 'ok', body: history },
      { kind: 'ok', body: unshifted },
      { kind: 'ok', body: noDisplay },
    ],
  };
  const data = createDetailDataFixture({ responses });
  const { user } = mountTaskDetail(data, { path: `/task/G-1/T-1?source=A&decision=${base.seq}` });
  const panel = screen.getByRole('tabpanel', { name: '결정' });
  await within(panel).findByText(/두 번째 근거/);

  for (const expected of [
    '원천 결정', '원천 입력', `#${history.source_input}`, '기록됨', '사람 판단 필요', '답변', '미기록', '실행 중', '답 미기록',
    ...history.responses!.flatMap(r => [r.situation, r.choice, r.reason, r.seq, r.run_id]),
    ...history.questions!.flatMap(q => [q.question, q.context, q.seq]),
    ...human.answers!.flatMap(a => [a.body, a.input_id, a.source_turn ?? '']),
    human.body, human.seq, human.turn_id ?? '', '판정 근거', '검토자 답 원문',
  ]) {
    expect(panel.textContent).toContain(expected);
  }
  expect(panel.querySelector('script')).toBeNull();
  expect(panel.querySelector('img')).toBeNull();

  // Linked chat on human_question suppresses duplicate Goal-level chat row.
  const related = within(panel).getByRole<HTMLAnchorElement>('link', { name: new RegExp(`관련 대화.*#${human.turn_id}`) });
  expect(new URL(related.href).pathname).toBe('/design/7');
  expect(new URL(related.href).searchParams.get('source')).toBe('A');
  expect(within(panel).queryByRole('link', { name: 'Goal 대화' })).toBeNull();

  // Source decision and response decision links preserve full seq precision.
  const sourceLink = within(panel).getByRole<HTMLAnchorElement>('link', { name: 'D3' });
  expect(new URL(sourceLink.href).searchParams.get('decision')).toBe('3');
  const responseLink = within(panel).getByRole<HTMLAnchorElement>('link', { name: `D${history.responses![1].seq}` });
  expect(new URL(responseLink.href).searchParams.get('decision')).toBe(history.responses![1].seq);

  // Stable keys keep the exact <pre> DOM node, focus and scroll position when earlier advice is inserted.
  const pre = [...panel.querySelectorAll('pre')].find(node => node.textContent === human.body)!;
  const scrollBox = pre.parentElement!;
  scrollBox.scrollTop = 93;
  pre.focus();
  expect(document.activeElement).toBe(pre);

  // Raw SourceBox copy button copies exact human question body.
  const copiedRaw: string[] = [];
  const clipDesc = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText: async (text: string) => { copiedRaw.push(text); } },
  });
  try {
    await user.click(within(scrollBox).getByRole('button', { name: '복사' }));
    expect(copiedRaw).toEqual([human.body]);
  } finally {
    if (clipDesc) Object.defineProperty(navigator, 'clipboard', clipDesc);
    else Reflect.deleteProperty(navigator, 'clipboard');
  }

  pre.focus();
  act(() => { data.store.tables({ project: 'A', tables: ['task_inputs', 'design_turns'] }); });
  await within(panel).findByText(/앞선 실패/);
  expect(document.activeElement).toBe(pre);
  expect(scrollBox.scrollTop).toBe(93);

  // Removing chat_id removes only the related link, rescues focus to D's head button, and restores Goal 대화 link.
  const relatedBefore = within(panel).getByRole<HTMLAnchorElement>('link', { name: /관련 대화/ });
  relatedBefore.focus();
  act(() => { data.store.tables({ project: 'A', tables: ['design_chats'] }); });
  await within(panel).findByRole('link', { name: 'Goal 대화' });
  expect(within(panel).queryByRole('link', { name: /관련 대화/ })).toBeNull();
  const head = within(panel).getByRole('button', { name: new RegExp(`D${base.seq}`) });
  expect(document.activeElement).toBe(head);
  expect(panel.textContent).toContain(human.answers![0].body);

  expect(head.getAttribute('aria-expanded')).toBe('true');
  await user.click(within(panel).getByRole('button', { name: '결정 다시 읽기' }));
  expect(data.calls.filter(call => call.method !== 'GET')).toHaveLength(0);
});

it('handles first-read errors vs empty, retains data on refresh errors, defers hidden-tab tables and coalesces in-flight tables', async () => {
  const d = makeDecision();
  const updated = makeDecision(d.seq, 'A', 'T-1', { reason: '새 근거' });
  const fresh = makeDecision(d.seq, 'A', 'T-1', { choice: '읽기 중 변경 반영' });
  const heldTables = deferred<void>();
  let releaseTables!: (body: unknown, status?: number) => void;

  const data = createDetailDataFixture({
    responses: {
      [listKey('A', 1, 'T-1')]: [
        { kind: 'error', status: 500, body: { error: 'first read failed' } },
        { kind: 'ok', body: pageBody([d]) },
        { kind: 'error', status: 500, body: { error: 'refresh read failed' } },
        { kind: 'ok', body: pageBody([updated]) },
        { kind: 'deferred', onRequest: resolve => { releaseTables = resolve; heldTables.resolve(); } },
        { kind: 'ok', body: pageBody([fresh]) },
      ],
      [detailKey(d.seq, 'A')]: [
        { kind: 'ok', body: d },
        { kind: 'ok', body: d },
        { kind: 'ok', body: updated },
        { kind: 'ok', body: updated },
        { kind: 'ok', body: fresh },
      ],
    },
  });

  const { user } = mountTaskDetail(data, { path: '/task/G-1/T-1?source=A&tab=decision' });
  const panel = screen.getByRole('tabpanel', { name: '결정' });

  // 1. First read error shows alert and NOT empty message.
  await within(panel).findByRole('alert');
  expect(panel.textContent).toContain('결정을 불러오지 못했습니다.');
  expect(panel.textContent).not.toContain('결정 기록이 없습니다.');

  // 2. Retry succeeds, expands D, then refresh failure retains data and last confirmed timestamp.
  await user.click(within(panel).getByRole('button', { name: '결정 다시 읽기' }));
  await within(panel).findByRole('button', { name: new RegExp(`D${d.seq}`) });
  expect(within(panel).queryByRole('alert')).toBeNull();
  await user.click(within(panel).getByRole('button', { name: new RegExp(`D${d.seq}`) }));
  await within(panel).findByText(/끝까지 읽기/);

  await user.click(within(panel).getByRole('button', { name: '결정 다시 읽기' }));
  await within(panel).findByRole('alert');
  expect(panel.textContent).toContain('마지막 확인');
  expect(panel.textContent).toContain('끝까지 읽기');

  // 3. Hidden tab defers tables read until re-selected; unsubscribed events do not trigger reads.
  const beforeEvents = decisionReads(data.calls).length;
  act(() => { data.store.tables({ project: 'A', tables: ['events'] }); });
  expect(decisionReads(data.calls)).toHaveLength(beforeEvents);
  await user.click(screen.getByRole('tab', { name: '로그' }));
  const hiddenCount = decisionReads(data.calls).length;
  act(() => { data.store.tables({ project: 'A', tables: ['decisions'] }); });
  expect(decisionReads(data.calls)).toHaveLength(hiddenCount);
  await user.click(screen.getByRole('tab', { name: '결정' }));
  await within(panel).findByText(/새 근거/);
  expect(within(panel).queryByRole('alert')).toBeNull();

  // 4. Second tables event during an in-flight read is not lost.
  act(() => { data.store.tables({ project: 'A', tables: ['runs'] }); });
  await heldTables.promise;
  act(() => { data.store.tables({ project: 'A', tables: ['decisions', 'design_chats'] }); });
  await act(async () => { releaseTables(pageBody([updated])); });
  await within(panel).findAllByText(/읽기 중 변경 반영/);
});

it('supports off-page D across paging, cancels held same-Task D and cross-source/task reads, rejects foreign D and defers while document hidden', async () => {
  const d = makeDecision();
  const b = makeDecision('12', 'B', 'T-1', { choice: 'B 초기 선택' });
  const bFresh = makeDecision('12', 'B', 'T-1', { choice: 'B 복귀 갱신' });
  let releaseLateA!: (body: unknown, status?: number) => void;
  let releaseLateD66!: (body: unknown, status?: number) => void;

  const data = createDetailDataFixture({
    tasks: { 'A/G-1/T-2': makeTaskDetail('A', 'G-1', 'T-2') },
    responses: {
      [listKey('A', 1, 'T-1')]: { kind: 'ok', body: pageBody([makeDecision('11')], 'A', 1, 51) },
      [listKey('A', 2, 'T-1')]: { kind: 'ok', body: pageBody([makeDecision('10')], 'A', 2, 51) },
      [listKey('A', 1, 'T-2')]: { kind: 'ok', body: pageBody([], 'A', 1, 0) },
      [listKey('B', 1, 'T-1')]: [
        { kind: 'ok', body: pageBody([b], 'B') },
        { kind: 'ok', body: pageBody([bFresh], 'B') },
      ],
      [detailKey(d.seq, 'A')]: [
        { kind: 'ok', body: d },
        { kind: 'deferred', onRequest: resolve => { releaseLateA = resolve; } },
      ],
      [detailKey('12', 'B')]: [
        { kind: 'ok', body: b },
        { kind: 'ok', body: bFresh },
      ],
      [detailKey('66', 'A')]: { kind: 'deferred', onRequest: resolve => { releaseLateD66 = resolve; } },
      [detailKey('67', 'A')]: { kind: 'ok', body: makeDecision('67', 'A', 'T-1', { reason: '새 D 전문' }) },
      [detailKey('55', 'A')]: { kind: 'ok', body: makeDecision('55', 'A', 'T-2') },
    },
  });

  const { user, navigate, setDocumentVisible } = mountTaskDetail(data, { path: `/task/G-1/T-1?source=A&decision=${d.seq}` });
  const panel = screen.getByRole('tabpanel', { name: '결정' });

  // Off-page D stays open across paging.
  await within(panel).findByText(/끝까지 읽기/);
  await user.click(within(panel).getByRole('button', { name: '다음' }));
  await within(panel).findByRole('button', { name: /D10/ });
  expect(within(panel).getByRole('button', { name: new RegExp(`D${d.seq}`) }).getAttribute('aria-expanded')).toBe('true');

  // Held D66 never blocks or overwrites D67; foreign D55 shows other-Task message.
  await navigate('/task/G-1/T-1?source=A&decision=66');
  await waitFor(() => expect(releaseLateD66).toBeTypeOf('function'));
  await navigate('/task/G-1/T-1?source=A&decision=67');
  await within(panel).findByText(/새 D 전문/);
  await act(async () => { releaseLateD66(makeDecision('66', 'A', 'T-1', { reason: '옛 D 전문' })); });
  expect(panel.textContent).not.toContain('옛 D 전문');

  await navigate('/task/G-1/T-1?source=A&decision=55');
  await within(panel).findByText('다른 Task의 결정입니다.');

  // Hidden document defers external source B reads; switching task discards late A response.
  await navigate('/task/G-1/T-1?source=B&tab=decision');
  await within(panel).findByRole('button', { name: /D12/ });
  await user.click(within(panel).getByRole('button', { name: /D12/ }));
  await within(panel).findAllByText(/B 초기 선택/);

  const bBefore = decisionReads(data.calls).length;
  await setDocumentVisible(false);
  act(() => { data.store.tables({ project: 'B', tables: ['decisions'] }); });
  expect(decisionReads(data.calls)).toHaveLength(bBefore);
  await setDocumentVisible(true);
  await within(panel).findAllByText(/B 복귀 갱신/);

  await navigate(`/task/G-1/T-1?source=A&decision=${d.seq}`);
  await waitFor(() => expect(releaseLateA).toBeTypeOf('function'));
  await navigate('/task/G-1/T-2?source=A&tab=decision');
  await within(panel).findByText('결정 기록이 없습니다.');
  await act(async () => { releaseLateA(makeDecision(d.seq, 'A', 'T-1', { reason: '늦은 A 응답' })); });
  expect(panel.textContent).not.toContain('늦은 A 응답');
  expect(within(panel).queryByRole('alert')).toBeNull();
});

it.each([false, true])('aborts hidden in-flight refresh, reruns once on return (failed=%s), and keeps scroll/error fold/focus', async failed => {
  const d = makeDecision();
  let releaseInFlight!: (body: unknown, status?: number) => void;
  let inFlightSignal: AbortSignal | null | undefined;
  const lateErrs: ((body: unknown, status?: number) => void)[] = [];
  const b = makeDecision('12', 'B', 'T-1');
  const data = createDetailDataFixture({
    responses: {
      [listKey('A', 1, 'T-1')]: [
        { kind: 'ok', body: pageBody([d]) },
        { kind: 'ok', body: pageBody([d]) },
        { kind: 'ok', body: pageBody([d]) },
        { kind: 'ok', body: pageBody([d]) },
        { kind: 'error', status: 500, body: { error: '반복 실패 1' } },
        { kind: 'error', status: 500, body: { error: '반복 실패 2' } },
      ],
      [detailKey(d.seq, 'A')]: [
        { kind: 'ok', body: d },
        { kind: 'ok', body: makeDecision(d.seq, 'A', 'T-1', { reason: '포커스 유지 근거' }) },
        { kind: 'deferred', onRequest: (resolve, signal) => { releaseInFlight = resolve; inFlightSignal = signal; } },
        failed
          ? { kind: 'error', status: 500, body: { error: '복귀 재조회 실패' } }
          : { kind: 'ok', body: makeDecision(d.seq, 'A', 'T-1', { reason: '복귀 후 받은 새 근거' }) },
        { kind: 'deferred', onRequest: resolve => { lateErrs.push(resolve); } },
      ],
      [listKey('B', 1, 'T-1')]: { kind: 'ok', body: pageBody([b], 'B') },
      [detailKey('12', 'B')]: { kind: 'ok', body: b },
    },
  });
  const { user, navigate } = mountTaskDetail(data, { path: `/task/G-1/T-1?source=A&decision=${d.seq}` });
  const panel = screen.getByRole('tabpanel', { name: '결정' });
  await within(panel).findByText(/끝까지 읽기/);

  // Focus & scroll survive SSE update.
  const chatLink = within(panel).getByRole('link', { name: 'Goal 대화' });
  panel.scrollTop = 217;
  chatLink.focus();
  act(() => { data.store.tables({ project: 'A', tables: ['decisions'] }); });
  await within(panel).findByText(/포커스 유지 근거/);
  expect(document.activeElement).toBe(chatLink);
  expect(panel.scrollTop).toBe(217);

  // Switching to Log tab aborts the in-flight refresh, discards its late settlement, and re-runs once on return.
  await user.click(within(panel).getByRole('button', { name: '결정 다시 읽기' }));
  await waitFor(() => expect(releaseInFlight).toBeTypeOf('function'));
  await user.click(screen.getByRole('tab', { name: '로그' }));
  expect(inFlightSignal?.aborted).toBe(true);
  await act(async () => {
    if (failed) releaseInFlight({ error: '취소된 숨김 실패' }, 500);
    else releaseInFlight(makeDecision(d.seq, 'A', 'T-1', { reason: '취소된 숨김 근거' }));
  });
  const beforeReturn = decisionReads(data.calls).length;
  await user.click(screen.getByRole('tab', { name: '결정' }));
  if (failed) {
    await within(panel).findByText(/복귀 재조회 실패/);
    expect(panel.textContent).toContain('포커스 유지 근거');
    expect(panel.textContent).toContain('마지막 확인');
    expect(panel.textContent).not.toContain('취소된 숨김 실패');
  } else {
    await within(panel).findByText(/복귀 후 받은 새 근거/);
    expect(panel.textContent).not.toContain('취소된 숨김 근거');
  }
  expect(decisionReads(data.calls)).toHaveLength(beforeReturn + 2);
  expect(panel.scrollTop).toBe(217);

  // Repeated failed refresh keeps error <details> open and <summary> focused.
  await user.click(within(panel).getByRole('button', { name: '결정 다시 읽기' }));
  await within(panel).findByText(/반복 실패 1/);
  const details = panel.querySelector<HTMLDetailsElement>('details')!;
  const summary = details.querySelector<HTMLElement>('summary')!;
  details.open = true;
  summary.focus();
  act(() => { data.store.tables({ project: 'A', tables: ['decisions'] }); });
  await within(panel).findByText(/반복 실패 2/);
  expect(details.open).toBe(true);
  expect(document.activeElement).toBe(summary);

  // Late cross-source error is discarded without leaking into B.
  await navigate('/task/G-1/T-1?source=B&tab=decision');
  await within(panel).findByRole('button', { name: /D12/ });
  for (const resolve of lateErrs) await act(async () => { resolve({ error: '늦은 A 실패' }, 500); });
  expect(within(panel).queryByRole('alert')).toBeNull();
});

it('keeps an in-flight round running on signals, but aborts and restarts when open decisions change', async () => {
  const d1 = makeDecision('1', 'A', 'T-1', { reason: '초기 D1' });
  const d2 = makeDecision('2', 'A', 'T-1', { reason: '초기 D2' });
  const r1List = deferred<void>(), r1Detail = deferred<void>();
  const r3List = deferred<void>(), r3Detail = deferred<void>();
  let releaseR1List!: (body: unknown, status?: number) => void;
  let releaseR1Detail!: (body: unknown, status?: number) => void;
  let sigR1List: AbortSignal | null | undefined;
  let sigR1Detail: AbortSignal | null | undefined;
  let releaseR3List!: (body: unknown, status?: number) => void;
  let releaseR3Detail!: (body: unknown, status?: number) => void;
  let sigR3List: AbortSignal | null | undefined;
  let sigR3Detail: AbortSignal | null | undefined;

  const data = createDetailDataFixture({
    responses: {
      [listKey('A', 1, 'T-1')]: [
        { kind: 'ok', body: pageBody([d1, d2]) },
        { kind: 'deferred', onRequest: (resolve, signal) => { releaseR1List = resolve; sigR1List = signal; r1List.resolve(); } },
        { kind: 'ok', body: pageBody([d1, d2]) },
        { kind: 'deferred', onRequest: (resolve, signal) => { releaseR3List = resolve; sigR3List = signal; r3List.resolve(); } },
        { kind: 'ok', body: pageBody([d1, d2]) },
      ],
      [detailKey('1', 'A')]: [
        { kind: 'ok', body: d1 },
        { kind: 'deferred', onRequest: (resolve, signal) => { releaseR1Detail = resolve; sigR1Detail = signal; r1Detail.resolve(); } },
        { kind: 'ok', body: makeDecision('1', 'A', 'T-1', { reason: '신호 후속 D1' }) },
        { kind: 'deferred', onRequest: (resolve, signal) => { releaseR3Detail = resolve; sigR3Detail = signal; r3Detail.resolve(); } },
        { kind: 'ok', body: makeDecision('1', 'A', 'T-1', { reason: '재시작 D1' }) },
      ],
      [detailKey('2', 'A')]: { kind: 'ok', body: makeDecision('2', 'A', 'T-1', { reason: '새 열림 D2' }) },
    },
  });

  const { user } = mountTaskDetail(data, { path: '/task/G-1/T-1?source=A&tab=decision' });
  const panel = screen.getByRole('tabpanel', { name: '결정' });
  await within(panel).findByRole('button', { name: /D1/ });
  await user.click(within(panel).getByRole('button', { name: /D1/ }));
  await within(panel).findByText(/초기 D1/);

  // 1. Signals during an in-flight round do not abort it and coalesce into one follow-up.
  act(() => { data.store.tables({ project: 'A', tables: ['decisions'] }); });
  await Promise.all([r1List.promise, r1Detail.promise]);
  const inFlightCount = decisionReads(data.calls).length;
  act(() => {
    data.store.tables({ project: 'A', tables: ['runs'] });
    data.store.tables({ project: 'A', tables: ['decisions', 'design_chats'] });
  });
  expect(sigR1List?.aborted).toBe(false);
  expect(sigR1Detail?.aborted).toBe(false);
  expect(decisionReads(data.calls)).toHaveLength(inFlightCount);
  await act(async () => {
    releaseR1List(pageBody([d1, d2]));
    releaseR1Detail(makeDecision('1', 'A', 'T-1', { reason: '중간 D1' }));
  });
  await within(panel).findByText(/신호 후속 D1/);
  expect(decisionReads(data.calls)).toHaveLength(inFlightCount + 2);

  // 2. Changing open decisions during an in-flight round aborts it and restarts for the new open set.
  act(() => { data.store.tables({ project: 'A', tables: ['decisions'] }); });
  await Promise.all([r3List.promise, r3Detail.promise]);
  await user.click(within(panel).getByRole('button', { name: /D2/ }));
  expect(sigR3List?.aborted).toBe(true);
  expect(sigR3Detail?.aborted).toBe(true);
  await within(panel).findByText(/재시작 D1/);
  await within(panel).findByText(/새 열림 D2/);
  await act(async () => {
    releaseR3List(pageBody([makeDecision('1', 'A', 'T-1', { choice: '끊긴 옛 목록' })]));
    releaseR3Detail(makeDecision('1', 'A', 'T-1', { reason: '끊긴 옛 D1' }));
  });
  expect(panel.textContent).not.toContain('끊긴 옛');
});

it('separates human original entries from designer interpretation and handles missing source and tell answers', async () => {
  const base = makeDecision();
  const chatAnswer = {
    input_id: '701', source_turn: '42', body: '설계자 해석 본문', at: base.at,
    source: {
      chat: 7, question: 64, input: 701, from: 40, to: 42,
      entries: [
        { turn: 40, role: 'question' as const, text: '질문 원문' },
        { turn: 42, role: 'human' as const, text: '정확도 위주로 가', attachments: ['spec.txt'] },
        { turn: 42, role: 'designer' as const, text: '정확도 우선으로 접수했습니다.' },
      ],
    },
  };
  const goneAnswer = { input_id: '702', source_turn: '43', body: '사라진 대화 해석', at: base.at };
  const tellAnswer = { input_id: '703', body: '직접 tell 답', at: base.at };
  const item = makeDecision(base.seq, 'A', 'T-1', {
    question_status: 'linked',
    questions: [{
      seq: '64', run_id: base.run_id, question: '우선순위', context: '',
      advice: [{
        run_id: '91', request_id: '64', status: 'human', run_status: 'succeeded',
        instruction: '사람에게 확인', result: '{}', started_at: base.at, finished_at: base.at,
        human_question: { seq: '64', body: '{"summary":"우선순위"}', at: base.at, chat_id: '7', turn_id: '40', answers: [chatAnswer, goneAnswer, tellAnswer] },
      }],
    }],
  });
  const data = createDetailDataFixture({
    responses: { [listKey()]: { kind: 'ok', body: pageBody([item]) }, [detailKey(base.seq)]: { kind: 'ok', body: item } },
  });
  mountTaskDetail(data, { path: `/task/G-1/T-1?source=A&decision=${base.seq}` });
  const panel = screen.getByRole('tabpanel', { name: '결정' });
  await within(panel).findByText('정확도 위주로 가');

  const originals = within(panel).getAllByRole('region', { name: '사람 원문' });
  const interps = within(panel).getAllByRole('region', { name: '설계자 해석 · 사람 결정 아님' });
  expect(originals).toHaveLength(2);
  expect(interps).toHaveLength(2);

  // ① Human original (data-user + attachment) and designer interpretation sit under separate headings.
  const humanWords = within(originals[0]).getByText('정확도 위주로 가');
  expect(humanWords.closest('[data-user]')).not.toBeNull();
  expect(within(originals[0]).getByText('spec.txt').closest('[data-user]')).not.toBeNull();
  expect(within(originals[0]).queryByText('설계자 해석 본문')).toBeNull();
  expect(within(interps[0]).getByText('설계자 해석 본문').closest('[data-user]')).toBeNull();

  // ② Task question and designer entries are labelled inside the original block.
  expect(within(originals[0]).getByText('Task 질문')).toBeTruthy();
  expect(within(originals[0]).getByText('질문 원문')).toBeTruthy();
  expect(within(originals[0]).getByText('설계자')).toBeTruthy();
  expect(within(originals[0]).getByText('정확도 우선으로 접수했습니다.').closest('[data-user]')).toBeNull();

  // ③ Missing source turn shows '원문 대화 없음' + interpretation; tell answer shows '사람 답'.
  expect(within(originals[1]).getByText('원문 대화 없음')).toBeTruthy();
  expect(within(interps[1]).getByText('사라진 대화 해석')).toBeTruthy();
  const direct = within(panel).getByRole('region', { name: '사람 답' });
  expect(within(direct).getByText('직접 tell 답').closest('[data-user]')).not.toBeNull();
});
