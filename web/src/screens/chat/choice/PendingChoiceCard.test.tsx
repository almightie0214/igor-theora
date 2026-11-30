import { Activity } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { deferred } from '../../chat-files/test-helpers';
import { readFixture, ready } from '../../workspace/test-harness';
import { ChatPane } from '../ChatPane';
import type { ChatRead } from '../types';
import type { DecisionSpec, TranscriptDetail, TranscriptTurn } from '../turns/types';
import { PendingChoiceCard } from './PendingChoiceCard';

const multiDecision: DecisionSpec = {
  questions: [
    {
      title: '어떻게 진행할까요?',
      description: '첫 질문 설명',
      recommended: 'a',
      options: [
        { id: 'b', label: '둘째', description: '둘째 설명' },
        { id: 'a', label: '첫째', description: '첫째 설명' },
      ],
    },
    {
      title: '두 번째 질문',
      recommended: 'x',
      options: [
        { id: 'y', label: '나중' },
        { id: 'x', label: '지금' },
      ],
    },
  ],
};

function makeTurn(id: number, decision: DecisionSpec = multiDecision, answer = '질문입니다'): TranscriptTurn {
  return { id, text: '요청', answer, delivery: 'done', decision };
}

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

function mountCard(
  props: {
    chatId?: number;
    turn?: TranscriptTurn;
    decision?: DecisionSpec;
    project?: string;
    withComposer?: boolean;
  } = {},
  fetchFn?: typeof fetch,
) {
  const f = readFixture(fetchFn);
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });
  const initialTurn = props.turn ?? makeTurn(73);
  const initialDecision = props.decision ?? initialTurn.decision!;
  const initialChatId = 'chatId' in props ? props.chatId : 7;
  const initialProject = props.project ?? 'A';
  const build = (overrides: Partial<typeof props> = {}) => {
    const turn = overrides.turn ?? initialTurn;
    const decision = overrides.decision ?? turn.decision ?? initialDecision;
    const chatId = 'chatId' in overrides ? overrides.chatId : initialChatId;
    const project = overrides.project ?? initialProject;
    const content = <PendingChoiceCard chatId={chatId} turn={turn} decision={decision} project={project} />;
    return props.withComposer
      ? <div className="chat-pane">{content}<div className="chat-compose-seat"><textarea aria-label="기본 입력칸" defaultValue="카드 전 작성값" /></div></div>
      : content;
  };
  const view = render(build(), { wrapper: f.Wrapper });
  return { ...f, view, rerender: (overrides: Partial<typeof props>) => view.rerender(build(overrides)) };
}

it('orders recommended options first, toggles accordions, and moves the same note node with value, selection, and focus', async () => {
  const user = userEvent.setup();
  let requests = 0;
  const { rerender } = mountCard({}, async () => { requests++; return Response.json({}); });

  const card = screen.getByRole('region', { name: '결정 질문' });
  const q0 = card.querySelector('[data-choice-question="0"]') as HTMLElement;
  const q1 = card.querySelector('[data-choice-question="1"]') as HTMLElement;
  const head0 = within(q0).getByRole('button', { name: '어떻게 진행할까요?' });
  const head1 = within(q1).getByRole('button', { name: '두 번째 질문' });

  expect(within(card).getByRole('button', { name: '결정 카드 닫기' })).toBeTruthy();
  expect(head0.getAttribute('aria-expanded')).toBe('true');
  expect(head1.getAttribute('aria-expanded')).toBe('false');
  expect(q1.querySelector('[data-choice-fieldset]')?.hasAttribute('hidden')).toBe(true);
  expect(card.querySelectorAll('[data-choice-note], input[type="file"]')).toHaveLength(0);
  expect(within(q0).getByRole('radiogroup', { name: '답을 선택하세요' })).toBeTruthy();

  const radios = within(q0).getAllByRole('radio') as HTMLInputElement[];
  expect(radios).toHaveLength(2);
  expect(radios.map(radio => radio.value)).toEqual(['a', 'b']);
  expect(radios.every(radio => !radio.checked)).toBe(true);
  expect(within(card).queryByRole('button', { name: /다음 질문|선택 보내기/ })).toBeNull();

  await user.click(head0);
  expect(head0.getAttribute('aria-expanded')).toBe('false');
  expect(q0.querySelector('[data-choice-fieldset]')?.hasAttribute('hidden')).toBe(true);
  await user.click(head0);
  expect(head0.getAttribute('aria-expanded')).toBe('true');

  await user.click(radios[0]);
  expect(radios[0].checked).toBe(true);
  const note = within(q0).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement;
  expect(note.placeholder).toBe('덧붙이기 (선택)');
  expect(q0.querySelector('[data-choice-option-box="a"]')?.contains(note)).toBe(true);

  const noteText = '  덧붙인 <글>\n둘째 줄  ';
  fireEvent.change(note, { target: { value: noteText } });
  note.focus();
  note.setSelectionRange(2, 6, 'backward');

  fireEvent.click(radios[1]);
  expect(within(q0).getByRole('textbox', { name: '덧붙이기 (선택)' })).toBe(note);
  expect(q0.querySelector('[data-choice-option-box="b"]')?.contains(note)).toBe(true);
  expect(q0.querySelectorAll('[data-choice-note]')).toHaveLength(1);
  expect(note.value).toBe(noteText);
  expect([note.selectionStart, note.selectionEnd, note.selectionDirection]).toEqual([2, 6, 'backward']);
  expect(document.activeElement).toBe(note);

  fireEvent.click(radios[0]);
  expect(q0.querySelector('[data-choice-option-box="a"]')?.contains(note)).toBe(true);
  expect(document.activeElement).toBe(note);

  rerender({ turn: makeTurn(73, multiDecision, '갱신된 답변') });
  expect(screen.getByRole('region', { name: '결정 질문' })).toBe(card);
  expect(within(q0).getAllByRole('radio')[0]).toBe(radios[0]);
  expect(within(q0).getByRole('textbox', { name: '덧붙이기 (선택)' })).toBe(note);
  expect(note.value).toBe(noteText);
  expect([note.selectionStart, note.selectionEnd, note.selectionDirection]).toEqual([2, 6, 'backward']);
  expect(document.activeElement).toBe(note);
  expect(requests).toBe(0);
});

it('advances across questions via button and Ctrl+Enter while ignoring IME and plain Enter', async () => {
  const user = userEvent.setup();
  let requests = 0;
  mountCard({}, async () => { requests++; return Response.json({}); });

  const card = screen.getByRole('region', { name: '결정 질문' });
  const q0 = card.querySelector('[data-choice-question="0"]') as HTMLElement;
  const q1 = card.querySelector('[data-choice-question="1"]') as HTMLElement;
  const head0 = within(q0).getByRole('button', { name: '어떻게 진행할까요?' });
  const head1 = within(q1).getByRole('button', { name: '두 번째 질문' });

  await user.click(within(q0).getAllByRole('radio')[0]);
  const note0 = within(q0).getByRole('textbox', { name: '덧붙이기 (선택)' });
  const nextBtn = within(card).getByRole('button', { name: '다음 질문 (Ctrl+Enter)' });
  expect(nextBtn.textContent).toBe('다음 질문');

  const plainEnter = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
  note0.dispatchEvent(plainEnter);
  expect(plainEnter.defaultPrevented).toBe(false);
  fireEvent.keyDown(note0, { key: 'Enter', ctrlKey: true, isComposing: true });
  expect(head0.getAttribute('aria-expanded')).toBe('true');
  expect(requests).toBe(0);

  await user.click(nextBtn);
  expect(head0.textContent).toBe('✓ 어떻게 진행할까요?: 첫째');
  expect(head0.getAttribute('aria-expanded')).toBe('false');
  expect(head1.getAttribute('aria-expanded')).toBe('true');
  expect(document.activeElement).toBe(head1);
  expect(requests).toBe(0);

  await user.click(head0);
  expect(head0.getAttribute('aria-expanded')).toBe('true');
  fireEvent.keyDown(note0, { key: 'Enter', ctrlKey: true });
  expect(head0.getAttribute('aria-expanded')).toBe('false');
  expect(head1.getAttribute('aria-expanded')).toBe('true');
  expect(document.activeElement).toBe(head1);
  expect(requests).toBe(0);
});

it('submits once while busy, freezes edits on 503 retry with identical payload, and converges on 409', async () => {
  const user = userEvent.setup();
  const posts: { path: string; body: Record<string, unknown> }[] = [];
  const firstPost = deferred<Response>();
  let nextResponse: Response | Promise<Response> = firstPost.promise;

  const { store } = mountCard({}, async (path, init) => {
    posts.push({ path: String(path), body: JSON.parse(String(init?.body)) as Record<string, unknown> });
    return nextResponse;
  });

  const card = screen.getByRole('region', { name: '결정 질문' });
  const q0 = card.querySelector('[data-choice-question="0"]') as HTMLElement;
  const q1 = card.querySelector('[data-choice-question="1"]') as HTMLElement;
  const closeBtn = within(card).getByRole('button', { name: '결정 카드 닫기' }) as HTMLButtonElement;

  const rawNote = '  초안에 반영해 주세요\n다음 줄  ';
  await user.click(within(q0).getAllByRole('radio')[0]);
  const note0 = within(q0).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement;
  fireEvent.change(note0, { target: { value: rawNote } });
  await user.click(within(card).getByRole('button', { name: '다음 질문 (Ctrl+Enter)' }));

  expect(q1.querySelector('[data-choice-note]')).toBeNull();
  await user.click(within(q1).getAllByRole('radio')[0]);
  const note1 = within(q1).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement;
  fireEvent.change(note1, { target: { value: ' \n\t ' } });

  const sendBtn = within(card).getByRole('button', { name: '선택 보내기 (Ctrl+Enter)' }) as HTMLButtonElement;
  expect(sendBtn.textContent).toBe('선택 보내기');

  fireEvent.keyDown(note1, { key: 'Enter', ctrlKey: true });
  fireEvent.keyDown(note1, { key: 'Enter', ctrlKey: true });
  expect(posts).toHaveLength(1);
  expect(posts[0].path).toBe('/design/choice/answer?project=A');
  expect(posts[0].body.chat).toBe(7);
  expect(posts[0].body.source_turn_id).toBe(73);
  expect(posts[0].body.accepts_choices).toBe(true);
  expect('model' in posts[0].body).toBe(false);
  expect(posts[0].body.answers).toEqual([{ option_id: 'a', text: rawNote }, { option_id: 'x' }]);
  expect(typeof posts[0].body.request_id).toBe('string');

  expect(sendBtn.disabled).toBe(true);
  expect(closeBtn.disabled).toBe(true);
  expect(note0.disabled).toBe(true);
  expect(note1.disabled).toBe(true);
  expect(within(card).getByRole('status', { name: '결정 카드' }).textContent).toBe('답 확인 중…');

  await act(async () => {
    firstPost.resolve(new Response(JSON.stringify({ error: '다시 확인하세요' }), { status: 503 }));
  });
  await waitFor(() => expect(within(card).getByRole('alert').textContent).toBe('다시 확인하세요'));
  expect(store.getSnapshot().signals.A?.tables.design_chats).toBe(1);
  expect(store.getSnapshot().signals.A?.tables.design_turns).toBe(1);
  const retryBtn = within(card).getByRole('button', { name: '같은 답 재확인' }) as HTMLButtonElement;
  expect(retryBtn.disabled).toBe(false);
  expect(closeBtn.disabled).toBe(false);
  expect(note0.disabled).toBe(true);
  expect(note1.disabled).toBe(true);
  expect(within(card).getByRole('status', { name: '결정 카드' }).textContent).toBe('같은 답 재확인 · 보내기 버튼을 다시 누르세요');

  const head1 = within(q1).getByRole('button', { name: '두 번째 질문' }) as HTMLButtonElement;
  expect(head1.disabled).toBe(true);

  nextResponse = new Response(JSON.stringify({ error: '다른 곳에서 답했습니다' }), { status: 409 });
  await user.click(retryBtn);
  await waitFor(() => expect(posts).toHaveLength(2));
  expect(posts[1]).toEqual(posts[0]);
  await waitFor(() => expect(store.getSnapshot().signals.A?.tables.design_turns).toBe(2));
  expect(within(card).getByRole('alert').textContent).toBe('다른 곳에서 답했습니다');
  expect(note1.disabled).toBe(false);
});

it('handles network uncertainty, 400 validation reset, and Ctrl+Enter on folded completed cards', async () => {
  const user = userEvent.setup();
  const posts: { path: string; body: Record<string, unknown> }[] = [];
  let mode: 'network' | 'bad' | 'ok' = 'network';

  const { store } = mountCard({}, async (path, init) => {
    posts.push({ path: String(path), body: JSON.parse(String(init?.body)) as Record<string, unknown> });
    if (mode === 'network') throw new TypeError('offline');
    if (mode === 'bad') return new Response(JSON.stringify({ error: 'gate 실행 파일 없음' }), { status: 400 });
    return Response.json({ chat: 7, turn: 99 });
  });

  const card = screen.getByRole('region', { name: '결정 질문' });
  const q0 = card.querySelector('[data-choice-question="0"]') as HTMLElement;
  const q1 = card.querySelector('[data-choice-question="1"]') as HTMLElement;

  await user.click(within(q0).getAllByRole('radio')[0]);
  await user.click(within(card).getByRole('button', { name: '다음 질문 (Ctrl+Enter)' }));
  await user.click(within(q1).getAllByRole('radio')[0]);

  const head0 = within(q0).getByRole('button', { name: '✓ 어떻게 진행할까요?: 첫째' });
  const head1 = within(q1).getByRole('button', { name: '두 번째 질문' });
  await user.click(head1);
  expect(head0.getAttribute('aria-expanded')).toBe('false');
  expect(head1.getAttribute('aria-expanded')).toBe('false');

  fireEvent.keyDown(head0, { key: 'Enter', ctrlKey: true });
  await waitFor(() => expect(within(card).getByRole('alert').textContent).toBe('답 전송 결과 미확인 · 같은 답을 재확인하세요'));
  expect(posts).toHaveLength(1);
  expect(head0.getAttribute('aria-expanded')).toBe('true');
  expect(store.getSnapshot().signals.A?.tables.design_turns ?? 0).toBe(0);
  expect(store.api.errors.getSnapshot().notices.some(n => n.error.kind === 'network')).toBe(true);

  mode = 'bad';
  await user.click(within(card).getByRole('button', { name: '같은 답 재확인' }));
  await waitFor(() => expect(within(card).getByRole('alert').textContent).toBe('gate 실행 파일 없음'));
  expect(posts[1]).toEqual(posts[0]);
  expect(store.getSnapshot().signals.A?.tables.design_turns).toBe(1);

  const secondRadio = within(q0).getAllByRole('radio')[1] as HTMLInputElement;
  expect(secondRadio.disabled).toBe(false);
  await user.click(secondRadio);
  mode = 'ok';
  await user.click(within(card).getByRole('button', { name: '선택 보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(posts).toHaveLength(3));
  expect(posts[2].body.request_id).not.toBe(posts[0].body.request_id);
  expect(posts[2].body.answers).toEqual([{ option_id: 'b' }, { option_id: 'x' }]);
  await waitFor(() => expect(store.getSnapshot().signals.A?.tables.design_turns).toBe(2));
});

it('handles close errors, in-flight locking, 200 composer focus restoration, and 409 silent convergence', async () => {
  const user = userEvent.setup();
  const posts: { path: string; body: Record<string, unknown> }[] = [];
  const inFlight = deferred<Response>();
  let closePlan: '503' | 'network' | 'deferred' | '409' = '503';

  const { store, rerender } = mountCard({ project: 'B', withComposer: true }, async (path, init) => {
    posts.push({ path: String(path), body: JSON.parse(String(init?.body)) as Record<string, unknown> });
    if (closePlan === '503') return new Response(JSON.stringify({ error: '닫기 저장 실패' }), { status: 503 });
    if (closePlan === 'network') throw new TypeError('닫기 연결 실패');
    if (closePlan === '409') return new Response(JSON.stringify({ error: '이미 닫힘' }), { status: 409 });
    return inFlight.promise;
  });

  const card = screen.getByRole('region', { name: '결정 질문' });
  const closeBtn = within(card).getByRole('button', { name: '결정 카드 닫기' }) as HTMLButtonElement;
  const radio0 = within(card).getAllByRole('radio')[0] as HTMLInputElement;
  await user.click(radio0);
  const note0 = within(card).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement;

  await user.click(closeBtn);
  await waitFor(() => expect(within(card).getByRole('alert').textContent).toBe('닫기 저장 실패'));
  expect(radio0.checked).toBe(true);
  expect(closeBtn.disabled).toBe(false);
  expect(store.getSnapshot().signals.B?.tables.design_turns ?? 0).toBe(0);

  closePlan = 'network';
  await user.click(closeBtn);
  await waitFor(() => expect(within(card).getByRole('alert').textContent).toBe('닫기 연결 실패'));
  expect(store.getSnapshot().signals.B?.tables.design_turns ?? 0).toBe(0);

  closePlan = 'deferred';
  fireEvent.click(closeBtn);
  fireEvent.click(closeBtn);
  expect(posts).toHaveLength(3);
  expect(posts[2]).toEqual({ path: '/design/choice/close?project=B', body: { chat: 7, source_turn_id: 73 } });
  expect(closeBtn.disabled).toBe(true);
  expect(radio0.disabled).toBe(true);
  expect(note0.disabled).toBe(true);
  expect(within(card).getByRole('status', { name: '결정 카드' }).textContent).toBe('결정 카드 닫는 중…');

  await act(async () => { inFlight.resolve(Response.json({ chat: 7 })); });
  await waitFor(() => expect(store.getSnapshot().signals.B?.tables.design_chats).toBe(1));
  expect(store.getSnapshot().signals.B?.tables.design_turns).toBe(1);
  const composer = screen.getByRole('textbox', { name: '기본 입력칸' }) as HTMLTextAreaElement;
  expect(composer.value).toBe('카드 전 작성값');
  expect(document.activeElement).toBe(composer);

  closePlan = '409';
  rerender({ turn: makeTurn(96) });
  const close96 = screen.getByRole('button', { name: '결정 카드 닫기' });
  close96.focus();
  await user.click(close96);
  await waitFor(() => expect(store.getSnapshot().signals.B?.tables.design_turns).toBe(2));
  expect(screen.queryByRole('alert')).toBeNull();
  expect(document.activeElement).not.toBe(composer);
});

it('isolates in-flight mutations across conversation switches and disables actions without chatId', async () => {
  const user = userEvent.setup();
  const inFlight = deferred<Response>();
  const posts: string[] = [];

  const { store, rerender } = mountCard({}, async path => {
    posts.push(String(path));
    if (posts.length === 1) return inFlight.promise;
    return Response.json({ chat: 8 });
  });

  const cardA = screen.getByRole('region', { name: '결정 질문' });
  await user.click(within(cardA).getByRole('button', { name: '결정 카드 닫기' }));
  expect(posts).toEqual(['/design/choice/close?project=A']);

  rerender({ chatId: 8, project: 'B', turn: makeTurn(73) });
  const cardB = screen.getByRole('region', { name: '결정 질문' });
  expect((within(cardB).getByRole('button', { name: '결정 카드 닫기' }) as HTMLButtonElement).disabled).toBe(false);
  expect(within(cardB).queryByRole('status', { name: '결정 카드' })).toBeNull();

  await act(async () => {
    inFlight.resolve(new Response(JSON.stringify({ error: 'stale A failure' }), { status: 503 }));
  });
  expect(screen.queryByRole('alert')).toBeNull();
  expect(store.getSnapshot().signals.A?.tables.design_chats ?? 0).toBe(0);

  await user.click(within(cardB).getByRole('button', { name: '결정 카드 닫기' }));
  await waitFor(() => expect(store.getSnapshot().signals.B?.tables.design_chats).toBe(1));
  expect(store.getSnapshot().signals.B?.tables.design_turns).toBe(1);

  rerender({ chatId: 0, project: 'A', turn: makeTurn(99, { questions: [multiDecision.questions[0]] }) });
  const unsavedCard = screen.getByRole('region', { name: '결정 질문' });
  expect((within(unsavedCard).getByRole('button', { name: '결정 카드 닫기' }) as HTMLButtonElement).disabled).toBe(true);
  await user.click(within(unsavedCard).getAllByRole('radio')[0]);
  expect((within(unsavedCard).getByRole('button', { name: '선택 보내기 (Ctrl+Enter)' }) as HTMLButtonElement).disabled).toBe(true);
});

it('integrates with ChatPane and DecisionCard, keeping card DOM across redraws and focusing composer on close', async () => {
  const user = userEvent.setup();
  const posts: { path: string; body: Record<string, unknown> }[] = [];
  const f = readFixture(async (path, init) => {
    if (init?.method !== 'POST') return Response.json({});
    posts.push({ path: String(path), body: JSON.parse(String(init?.body)) as Record<string, unknown> });
    return Response.json({ chat: 7 });
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });

  const singleDecision: DecisionSpec = {
    questions: [{ title: '진행 방식', options: [{ id: 'a', label: '하나' }] }],
  };
  const makeDetail = (answer: string, pendingChoice: number, closedAt?: string): TranscriptDetail => ({
    chat: { id: 7, project: 'A', title: '설계 대화', pending_choice: pendingChoice },
    drafts: [],
    turns: [{
      id: 70,
      text: '내 글',
      created_at: '2026-10-17T00:00:00Z',
      answer,
      answered_at: '2026-10-17T00:01:00Z',
      delivery: 'done',
      choice_closed_at: closedAt,
      decision: singleDecision,
    }],
  });
  const renderPane = (detail: TranscriptDetail) => (
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
      detail={ready(detail) as ChatRead} active attention={false} />
  );

  const view = render(renderPane(makeDetail('저장 답', 70)), { wrapper: f.Wrapper });
  const composer = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));
  const card = screen.getByRole('region', { name: '결정 질문' });
  const radio = within(card).getByRole('radio') as HTMLInputElement;
  await user.click(radio);
  const note = within(card).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement;
  fireEvent.change(note, { target: { value: '메모 유지' } });
  note.focus();
  note.setSelectionRange(1, 3);

  // Redraw with updated answer bubble preserves the open card, radio, note node, selection, and focus.
  view.rerender(renderPane(makeDetail('저장 답 갱신', 70)));
  expect(screen.getByText('저장 답 갱신')).toBeTruthy();
  expect(screen.getByRole('region', { name: '결정 질문' })).toBe(card);
  expect(within(card).getByRole('radio')).toBe(radio);
  expect(within(card).getByRole('textbox', { name: '덧붙이기 (선택)' })).toBe(note);
  expect([note.value, note.selectionStart, note.selectionEnd]).toEqual(['메모 유지', 1, 3]);
  expect(document.activeElement).toBe(note);

  // Closing posts /design/choice/close, invalidates store tables, and focuses the composer textarea.
  await user.click(within(card).getByRole('button', { name: '결정 카드 닫기' }));
  await waitFor(() => expect(posts).toEqual([{ path: '/design/choice/close?project=A', body: { chat: 7, source_turn_id: 70 } }]));
  expect(f.store.getSnapshot().signals.A?.tables.design_chats).toBe(1);
  expect(document.activeElement).toBe(composer);

  view.rerender(renderPane(makeDetail('저장 답 갱신', 0, '2026-10-17T00:05:00Z')));
  expect(within(screen.getByRole('region', { name: '결정 질문' })).getByText('닫음')).toBeTruthy();
});

it.each(['503', 'network'] as const)('settles answer failure (%s) while hidden in Activity and restores retryable state on return', async kind => {
  const user = userEvent.setup();
  const inFlight = deferred<Response>();
  const posts: Record<string, unknown>[] = [];
  const f = readFixture(async (_path, init) => {
    posts.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
    if (posts.length === 1) return inFlight.promise;
    return Response.json({ chat: 7, turn: 88 });
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const single: DecisionSpec = { questions: [{ title: '진행 방식', options: [{ id: 'a', label: '하나' }] }] };
  const turn = makeTurn(80, single);
  const renderWithMode = (mode: 'visible' | 'hidden') => (
    <Activity mode={mode}>
      <PendingChoiceCard chatId={7} turn={turn} decision={single} project="A" />
    </Activity>
  );

  const view = render(renderWithMode('visible'), { wrapper: f.Wrapper });
  const card = screen.getByRole('region', { name: '결정 질문' });
  await user.click(within(card).getByRole('radio'));
  const note = within(card).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement;
  fireEvent.change(note, { target: { value: '숨김 전 메모' } });
  await user.click(within(card).getByRole('button', { name: '선택 보내기 (Ctrl+Enter)' }));
  expect(posts).toHaveLength(1);
  expect(within(card).getByRole('status', { name: '결정 카드' }).textContent).toBe('답 확인 중…');

  // Hide the screen via Activity while the answer POST is still in flight, then settle with failure.
  view.rerender(renderWithMode('hidden'));
  await act(async () => {
    if (kind === '503') inFlight.resolve(new Response(JSON.stringify({ error: '숨김 중 503' }), { status: 503 }));
    else inFlight.reject(new TypeError('offline while hidden'));
  });
  expect(f.store.getSnapshot().signals.A?.tables.design_turns ?? 0).toBe(0);

  // Returning to visible unlocks retry with the preserved error, note, and identical request_id.
  view.rerender(renderWithMode('visible'));
  const restored = screen.getByRole('region', { name: '결정 질문' });
  expect(within(restored).getByRole('alert').textContent).toBe(
    kind === '503' ? '숨김 중 503' : '답 전송 결과 미확인 · 같은 답을 재확인하세요',
  );
  expect(within(restored).getByRole('status', { name: '결정 카드' }).textContent).toBe('같은 답 재확인 · 보내기 버튼을 다시 누르세요');
  expect((within(restored).getByRole('textbox', { name: '덧붙이기 (선택)' }) as HTMLTextAreaElement).value).toBe('숨김 전 메모');
  if (kind === '503') expect(f.store.getSnapshot().signals.A?.tables.design_turns).toBe(1);
  else expect(f.store.api.errors.getSnapshot().notices.some(n => n.error.kind === 'network')).toBe(true);

  const retryBtn = within(restored).getByRole('button', { name: '같은 답 재확인' }) as HTMLButtonElement;
  expect(retryBtn.disabled).toBe(false);
  expect((within(restored).getByRole('button', { name: '결정 카드 닫기' }) as HTMLButtonElement).disabled).toBe(false);
  await user.click(retryBtn);
  await waitFor(() => expect(posts).toHaveLength(2));
  expect(posts[1]).toEqual(posts[0]);
});

it.each(['503', 'network'] as const)('settles close failure (%s) while hidden in Activity and re-enables controls on return', async kind => {
  const user = userEvent.setup();
  const inFlight = deferred<Response>();
  const posts: Record<string, unknown>[] = [];
  const f = readFixture(async (_path, init) => {
    posts.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
    if (posts.length === 1) return inFlight.promise;
    return Response.json({ chat: 7 });
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const single: DecisionSpec = { questions: [{ title: '닫기 확인', options: [{ id: 'a', label: '하나' }] }] };
  const turn = makeTurn(81, single);
  const renderWithMode = (mode: 'visible' | 'hidden') => (
    <Activity mode={mode}>
      <PendingChoiceCard chatId={7} turn={turn} decision={single} project="A" />
    </Activity>
  );

  const view = render(renderWithMode('visible'), { wrapper: f.Wrapper });
  const card = screen.getByRole('region', { name: '결정 질문' });
  await user.click(within(card).getByRole('radio'));
  await user.click(within(card).getByRole('button', { name: '결정 카드 닫기' }));
  expect(posts).toHaveLength(1);
  expect(within(card).getByRole('status', { name: '결정 카드' }).textContent).toBe('결정 카드 닫는 중…');

  view.rerender(renderWithMode('hidden'));
  await act(async () => {
    if (kind === '503') inFlight.resolve(new Response(JSON.stringify({ error: '닫기 503 실패' }), { status: 503 }));
    else inFlight.reject(new TypeError('닫기 네트워크 끊김'));
  });

  view.rerender(renderWithMode('visible'));
  const restored = screen.getByRole('region', { name: '결정 질문' });
  expect(within(restored).getByRole('alert').textContent).toBe(kind === '503' ? '닫기 503 실패' : '닫기 네트워크 끊김');
  expect(within(restored).queryByRole('status', { name: '결정 카드' })).toBeNull();
  expect((within(restored).getByRole('radio') as HTMLInputElement).checked).toBe(true);
  expect((within(restored).getByRole('radio') as HTMLInputElement).disabled).toBe(false);
  const closeBtn = within(restored).getByRole('button', { name: '결정 카드 닫기' }) as HTMLButtonElement;
  expect(closeBtn.disabled).toBe(false);

  await user.click(closeBtn);
  await waitFor(() => expect(posts).toHaveLength(2));
  await waitFor(() => expect(f.store.getSnapshot().signals.A?.tables.design_chats).toBe(1));
});
