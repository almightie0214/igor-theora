import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { buildDraftFile } from '../../chat-files/files';
import { mediaDoubles } from '../../chat-files/test-helpers';
import { readFixture } from '../../workspace/test-harness';
import { ChatStreamContext } from '../LiveResponse';
import { ChatTestStream, streamEvent } from '../test-helpers';
import { timeline } from '../timeline';
import { ChatTranscript } from './ChatTranscript';
import type { ChatTranscriptProps } from './ChatTranscript';
import type { LocalRequest, TranscriptTurn } from './types';

let media: ReturnType<typeof mediaDoubles>;

beforeEach(() => {
  media = mediaDoubles();
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  media.restore();
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

function renderTranscript(props: Partial<ChatTranscriptProps> & { turns: readonly TranscriptTurn[] }, fetchFn?: typeof fetch) {
  const f = readFixture(fetchFn);
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });
  const { turns, items: initialItems, ...rest } = props;
  const chat = props.chat ?? { id: 7, project: 'A', title: 'Room' };
  const make = (overrides: Partial<ChatTranscriptProps> = {}) => {
    const nextTurns = overrides.turns ?? turns;
    const nextItems = overrides.items ?? (overrides.turns ? timeline(nextTurns, []) : initialItems ?? timeline(nextTurns, []));
    return (
      <>
        <ChatTranscript
          items={nextItems}
          turns={nextTurns}
          chat={overrides.chat ?? chat}
          project={overrides.project ?? 'A'}
          active={overrides.active ?? true}
          {...rest}
          {...overrides}
        />
      </>
    );
  };
  const view = render(make(), { wrapper: f.Wrapper });
  return { ...f, view, rerender: (overrides: Partial<ChatTranscriptProps>) => view.rerender(make(overrides)) };
}

it('renders user/answer/review/revise/error/steered turns, toggles meta without requests, and copies independently', async () => {
  const user = userEvent.setup();
  let calls = 0;
  const turns: TranscriptTurn[] = [
    {
      id: 1,
      text: 'retro 카드 c-7를 상담하자',
      created_at: '2026-10-17T01:00:00Z',
      answer: '**굵은 답**\n\n본문 내용',
      answered_at: '2026-10-17T01:01:10Z',
      answered_model: 'codex/gpt-5',
      uncached: 400,
      cached: 600,
      output: 200,
      delivery: 'done',
      forwardable: true,
    },
    {
      id: 2,
      kind: 'review',
      text: '설계 리뷰 · g1 r1',
      created_at: '2026-10-17T01:02:00Z',
      answer: '설계 리뷰 r1: PASS.',
      answered_at: '2026-10-17T01:02:30Z',
      delivery: 'done',
      forwardable: false,
    },
    {
      id: 3,
      kind: 'revise',
      text: '설계 리뷰 r1 (run 12)\n지적 1: 고치세요',
      created_at: '2026-10-17T01:03:00Z',
      error: '모델 응답 오류',
      answered_at: '2026-10-17T01:03:20Z',
      delivery: 'done',
    },
    {
      id: 4,
      text: '끼어든 요청',
      created_at: '2026-10-17T01:04:00Z',
      answer: '추가 지시를 반영해 이어서 진행합니다.',
      answered_at: '2026-10-17T01:04:10Z',
      delivery: 'steered',
    },
    {
      id: 5,
      text: '취소된 메시지',
      created_at: '2026-10-17T01:05:00Z',
      delivery: 'cancelled',
    },
  ];
  const { rerender } = renderTranscript({ turns }, async () => {
    calls++;
    return Response.json({ ok: true });
  });

  expect(screen.getByText('회고 카드 c-7를 상담하자')).toBeTruthy();
  expect(screen.getByText('굵은 답').tagName).toBe('STRONG');
  expect(screen.getByText('설계 검토 · g1 r1')).toBeTruthy();
  expect(screen.getByText('설계 검토 r1: PASS.')).toBeTruthy();
  expect(screen.getByText('검토 지적 반영 · r1')).toBeTruthy();
  expect(screen.getByText('검토 지적 보기')).toBeTruthy();
  expect(screen.getByText('모델 응답 오류')).toBeTruthy();
  expect(screen.getByText('추가 지시를 반영해 이어서 진행합니다.')).toBeTruthy();
  expect(screen.queryByText('취소된 메시지')).toBeNull();
  expect(screen.getAllByRole('button', { name: '다른 프로젝트로 보내기' })).toHaveLength(1);

  const firstTurn = document.querySelector('[data-thread-turn="1"]') as HTMLElement;
  const metaToggle = within(firstTurn).getByRole('button', { name: /모델·토큰/ });
  expect(metaToggle.getAttribute('aria-expanded')).toBe('false');
  expect(within(firstTurn).queryByText(/codex\/gpt-5/)).toBeNull();

  // Copy works while meta is collapsed and copies exact raw markdown text.
  const copyButtons = within(firstTurn).getAllByRole('button', { name: '복사' });
  await user.click(copyButtons[1]);
  expect(await navigator.clipboard.readText()).toBe('**굵은 답**\n\n본문 내용');
  expect(metaToggle.getAttribute('aria-expanded')).toBe('false');

  // Toggle meta open via keyboard, verify persistence across rerender.
  metaToggle.focus();
  await user.keyboard('{Enter}');
  expect(metaToggle.getAttribute('aria-expanded')).toBe('true');
  expect(within(firstTurn).getByText('codex/gpt-5 · 소요 1분 10초 · 입력 1.0k (캐시 600) · 출력 200')).toBeTruthy();
  rerender({ turns: [...turns] });
  expect(within(firstTurn).getByRole('button', { name: /모델·토큰/ }).getAttribute('aria-expanded')).toBe('true');
  expect(document.activeElement).toBe(metaToggle);
  expect(calls).toBe(0);

  // Unmeasured model shows fallback text on error turn.
  const thirdTurn = document.querySelector('[data-thread-turn="3"]') as HTMLElement;
  await user.click(within(thirdTurn).getByRole('button', { name: /모델·토큰/ }));
  expect(within(thirdTurn).getByText(/실제 모델 미측정/)).toBeTruthy();
});

it('renders answered, closed, pending, register, and inactive decision cards while keeping answer turn replies', () => {
  const turns: TranscriptTurn[] = [
    {
      id: 10,
      text: '설계해줘',
      created_at: '2026-10-17T01:00:00Z',
      answer: '결정이 필요합니다.',
      answered_at: '2026-10-17T01:00:10Z',
      delivery: 'done',
      decision: {
        questions: [
          { title: '방식', options: [{ id: 'a', label: 'A안' }, { id: 'b', label: 'B안' }] },
          { title: '일정', options: [{ id: 'now', label: '지금' }] },
        ],
      },
    },
    {
      id: 11,
      kind: 'answer',
      source_turn_id: 10,
      text: '방식: A안 — 빠름\n  추가 메모\n일정: 지금',
      created_at: '2026-10-17T01:01:00Z',
      answer: '선택을 반영했습니다.',
      answered_at: '2026-10-17T01:01:20Z',
      delivery: 'done',
      attachments: [{ id: 50, name: 'spec.txt', mime: 'text/plain', size: 128 }],
    },
    {
      id: 12,
      text: '닫힐 카드',
      created_at: '2026-10-17T01:02:00Z',
      answer: '질문입니다.',
      answered_at: '2026-10-17T01:02:10Z',
      delivery: 'done',
      choice_closed_at: '2026-10-17T01:03:00Z',
      decision: { questions: [{ title: '닫힌 질문', options: [{ id: 'x', label: 'X' }] }] },
    },
    {
      id: 13,
      kind: 'review',
      text: '설계 리뷰 · g1 r1',
      created_at: '2026-10-17T01:04:00Z',
      answer: '설계 리뷰 r1: PASS.',
      answered_at: '2026-10-17T01:04:10Z',
      delivery: 'done',
      decision: {
        kind: 'register',
        questions: [{
          title: 'Goal g1를 등록할까요?',
          recommended: 'go',
          options: [{ id: 'later', label: '아직' }, { id: 'go', label: '등록', description: '바로 등록합니다' }],
        }],
      },
    },
  ];
  renderTranscript({ turns, chat: { id: 7, project: 'A', title: 'Room', pending_choice: 13 } });

  // Answered decision card shows checkmarked lines, flat attachment, and hides duplicate user bubble for turn 11.
  const answered = document.querySelector('[data-choice="10"]') as HTMLElement;
  expect(answered.matches('.astryx-card[role="region"]')).toBe(true);
  expect(answered.textContent).toContain('✓ 방식: A안 — 빠름\n  추가 메모');
  expect(answered.textContent).toContain('✓ 일정: 지금');
  expect(within(answered).getByRole('link', { name: /spec.txt/ }).getAttribute('href')).toBe('/api/design/attachment/50?project=A');
  expect(within(answered).getByRole('img', { name: '반영됨' })).toBeTruthy();
  expect(document.querySelector('[data-message="11:user"]')).toBeNull();
  expect(screen.getByText('선택을 반영했습니다.')).toBeTruthy();

  // Closed card shows question title, 닫음 label, closed timestamp, no answered checkmark/delivery, and no inputs/buttons.
  const closed = document.querySelector('[data-choice="12"]') as HTMLElement;
  expect(closed.matches('.astryx-card[role="region"]')).toBe(true);
  expect(within(closed).getByRole('heading', { name: '닫힌 질문' })).toBeTruthy();
  expect(within(closed).getByText('닫음')).toBeTruthy();
  expect(closed.querySelector('time')?.textContent).toMatch(/^\d{2}:\d{2}$/);
  expect(closed.textContent).not.toContain('✓');
  expect(within(closed).queryByRole('img', { name: '반영됨' })).toBeNull();
  expect(within(closed).queryByRole('button')).toBeNull();
  expect(within(closed).queryByRole('textbox')).toBeNull();
  expect(within(closed).queryByRole('list')).toBeNull();

  // Pending register card shows recommended option first as interactive radios.
  const register = document.querySelector('[data-choice="13"]') as HTMLElement;
  expect(register.getAttribute('data-choice-kind')).toBe('register');
  const radios = within(register).getAllByRole('radio') as HTMLInputElement[];
  expect(radios.map(radio => radio.value)).toEqual(['go', 'later']);
  const optionBoxes = register.querySelectorAll('[data-choice-option-box]');
  expect(optionBoxes[0].textContent).toContain('등록');
  expect(optionBoxes[0].textContent).toContain('추천');
  expect(optionBoxes[1].textContent).toContain('아직');
});

it('transitions pending decision cards to answered and closed states on update without rendering invalid timestamps', () => {
  const pendingTurnItem: TranscriptTurn = {
    id: 13,
    kind: 'review',
    text: '설계 리뷰 · g1 r1',
    created_at: '2026-10-17T01:04:00Z',
    answer: '설계 리뷰 r1: PASS.',
    answered_at: '2026-10-17T01:04:10Z',
    delivery: 'done',
    decision: {
      kind: 'register',
      questions: [{
        title: 'Goal g1를 등록할까요?',
        recommended: 'go',
        options: [{ id: 'later', label: '아직' }, { id: 'go', label: '등록' }],
      }],
    },
  };
  const { rerender } = renderTranscript({
    turns: [pendingTurnItem],
    chat: { id: 7, project: 'A', title: 'Room', pending_choice: 13 },
  });
  expect(within(document.querySelector('[data-choice="13"]') as HTMLElement).getAllByRole('radio')).toHaveLength(2);

  // Transition to closed without a valid timestamp omits <time> and removes options.
  rerender({
    turns: [{ ...pendingTurnItem, choice_closed_at: '0001-01-01T00:00:00Z' }],
    chat: { id: 7, project: 'A', title: 'Room', pending_choice: 0 },
  });
  const closedCard = document.querySelector('[data-choice="13"]') as HTMLElement;
  expect(closedCard.querySelector('time')).toBeNull();
  expect(within(closedCard).getByText('닫음')).toBeTruthy();
  expect(within(closedCard).queryByRole('radiogroup')).toBeNull();

  // Transition to answered displays checkmarked answer, delivery status, and designer reply.
  rerender({
    turns: [
      pendingTurnItem,
      {
        id: 14,
        kind: 'answer',
        source_turn_id: 13,
        text: 'Goal g1를 등록할까요?: 등록',
        created_at: '2026-10-17T01:05:00Z',
        answer: 'Goal g1를 등록했습니다.',
        answered_at: '2026-10-17T01:05:10Z',
        delivery: 'done',
      },
    ],
    chat: { id: 7, project: 'A', title: 'Room', pending_choice: 0 },
  });
  const answeredRegister = document.querySelector('[data-choice="13"]') as HTMLElement;
  expect(answeredRegister.textContent).toContain('✓ Goal g1를 등록할까요?: 등록');
  expect(within(answeredRegister).getByRole('img', { name: '반영됨' })).toBeTruthy();
  expect(within(answeredRegister).queryByRole('radiogroup')).toBeNull();
  const registered = screen.getByText('Goal g1를 등록했습니다.');
  expect(registered.closest('.astryx-chat-system-message')).toBeTruthy();
  expect(registered.closest('.astryx-chat-message')).toBeNull();
});

it('renders task_question as a notice with its status notice below and updates it live', () => {
  const initial: TranscriptTurn[] = [{
    id: 20,
    kind: 'task_question',
    created_at: '2026-10-17T01:00:00Z',
    answered_at: '2026-10-17T01:00:00Z',
    answer: 'API 형식을 JSON으로 유지할까요?',
    task_question_seq: 3,
    task_answer_status: '답 미접수',
    delivery: 'done',
  }];
  const { rerender } = renderTranscript({ turns: initial });
  const article = document.querySelector('[data-thread-turn="20"]') as HTMLElement;
  const notice = article.querySelector('[data-message="20:answer"]') as HTMLElement;
  const status = article.querySelector('[data-task-answer-status]') as HTMLElement;
  expect(notice.textContent).toContain('Task 질문 · API 형식을 JSON으로 유지할까요?');
  expect(notice.querySelector('time')).toBeTruthy();
  expect(within(notice).getByRole('button', { name: '복사' })).toBeTruthy();
  expect(article.querySelector('.astryx-chat-message')).toBeNull();
  expect(notice.contains(status)).toBe(false);
  expect(notice.nextElementSibling).toBe(status);
  expect(status.tagName).toBe('DIV');
  expect(status.textContent).toBe('답 미접수');

  rerender({
    turns: [{
      ...initial[0],
      task_answer_input: 12,
      task_answer_status: 'Task 답을 입력 12로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다.',
    }],
  });
  expect(status.textContent).toContain('입력 12로 접수했습니다');
});

it('opens sent photo attachments across turns via PhotoViewerProvider and restores focus on close', async () => {
  const user = userEvent.setup();
  const paths: string[] = [];
  const turns: TranscriptTurn[] = [
    {
      id: 30,
      text: '첫 사진',
      created_at: '2026-10-17T01:00:00Z',
      delivery: 'done',
      attachments: [
        { id: 101, name: 'first.png', mime: 'image/png', size: 1024 },
        { id: 102, name: 'notes.md', mime: 'text/markdown', size: 512 },
      ],
    },
    {
      id: 31,
      text: '',
      created_at: '2026-10-17T01:01:00Z',
      delivery: 'done',
      attachments: [{ id: 103, name: 'second.jpg', mime: 'image/jpeg', size: 2048 }],
    },
  ];
  renderTranscript({ turns }, async path => {
    paths.push(String(path));
    return new Response(new Uint8Array([1, 2, 3]));
  });

  // Attachment-only turn 31 has no copy button.
  const secondTurn = document.querySelector('[data-thread-turn="31"]') as HTMLElement;
  expect(within(secondTurn).queryByRole('button', { name: '복사' })).toBeNull();
  expect(screen.getByRole('link', { name: /notes.md/ }).getAttribute('href')).toBe('/api/design/attachment/102?project=A');

  const trigger = screen.getByRole('button', { name: '사진 보기 · first.png' });
  trigger.focus();
  await user.click(trigger);
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  expect(within(dialog).getByText('1 / 2')).toBeTruthy();
  await waitFor(() => expect(paths).toEqual(['/api/design/attachment/101?project=A']));

  await user.click(within(dialog).getByRole('button', { name: '다음 사진' }));
  expect(within(dialog).getByText('2 / 2')).toBeTruthy();
  await waitFor(() => expect(paths).toEqual(['/api/design/attachment/101?project=A', '/api/design/attachment/103?project=A']));

  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(trigger);
});

it('executes queue commands, renders local bubbles, and marks unread turns only while active', async () => {
  const user = userEvent.setup();
  const posts: { path: string; body: unknown }[] = [];
  const turns: TranscriptTurn[] = [
    { id: 40, text: '실행 중 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'running', unread: true },
    { id: 41, text: '대기 중인 질문', created_at: '2026-10-17T01:01:00Z', delivery: 'queued', edit_version: 2 },
  ];
  const localFiles = [await buildDraftFile('draft.png', 'image/png', new Uint8Array([9, 8]))];
  const localRequests: LocalRequest[] = [
    { key: 'A:7', at: '2026-10-17T01:02:00Z', state: 'sending', payload: { request_id: 'req-1', text: '전송 중 글' }, files: localFiles },
    { key: 'A:7', at: '2026-10-17T01:03:00Z', state: 'rejected', reason: '너무 깁니다', payload: { request_id: 'req-2', text: '거절된 글' }, files: [] },
  ];
  const localActions: string[] = [];
  const { rerender } = renderTranscript(
    { turns, active: false, localRequests, activeLocalKey: 'A:7', onLocalAction: req => localActions.push(req.payload.request_id) },
    async (path, init) => {
      posts.push({ path: String(path), body: init?.body ? JSON.parse(String(init.body)) : null });
      return Response.json({ input: { id: 41, delivery: 'steer' } });
    },
  );

  // Hidden/inactive pane must not mark turns read.
  expect(posts).toEqual([]);

  // Becoming active sends exactly one /design/read POST for unread non-cancelled turns.
  rerender({ turns, active: true, localRequests, activeLocalKey: 'A:7', onLocalAction: req => localActions.push(req.payload.request_id) });
  await waitFor(() => expect(posts).toEqual([
    { path: '/design/read?project=A', body: { chat: 7, turns: [40] } },
  ]));

  // Local bubbles show sending spinner and rejected action button with reason.
  expect(screen.getByRole('img', { name: '보내는 중' })).toBeTruthy();
  const rejectedBtn = screen.getByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' });
  const descriptionId = rejectedBtn.getAttribute('aria-describedby');
  expect(descriptionId && document.getElementById(descriptionId)?.textContent).toBe('너무 깁니다');
  await user.click(rejectedBtn);
  expect(localActions).toEqual(['req-2']);

  // Queued turn triggers /design/queue/now on 끼어들기.
  await user.click(screen.getByRole('button', { name: '끼어들기' }));
  await waitFor(() => expect(posts[1]).toEqual({
    path: '/design/queue/now?project=A',
    body: { chat: 7, turn: 41, edit_version: 2 },
  }));
});

it('interleaves Task news with turns in chronological order and keeps §5.18 answer-column seat order', () => {
  const f = readFixture();
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const sources: ChatTestStream[] = [];
  const create = (path: string) => { const s = new ChatTestStream(path); sources.push(s); return s; };
  const turns: TranscriptTurn[] = [
    {
      id: 60,
      run_id: 600,
      text: '작업해줘',
      created_at: '2026-10-17T01:00:00Z',
      delivery: 'running',
      asks: [{
        run: 600,
        status: 'pending',
        request: { seq: 1, kind: 'run', argv: ['git', 'status'], cwd: '/repo', outside: false, reason: '상태 확인' },
      }],
      answer: '저장된 답변',
      answered_at: '2026-10-17T01:02:00Z',
      undo: ['a.ts'],
      decision: { questions: [{ title: '계속할까요?', options: [{ id: 'y', label: '예' }] }] },
    },
  ];
  const news = [{ key: 'n1', at: '2026-10-17T01:05:00Z', text: 'T-1 · 완료', href: '/task/g/t?source=A' }];
  const items = timeline(turns, news);
  render(
    <>
      <ChatStreamContext value={create}>
        <ChatTranscript items={items} turns={turns} chat={{ id: 7, project: 'A', title: 'Room', pending_choice: 60 }}
          project="A" active live={60} />
      </ChatStreamContext>
    </>,
    { wrapper: f.Wrapper },
  );
  act(() => sources[0].emit('snapshot', 1, { chat: 7, turn: 60, run: 600, items: [streamEvent(1, 'end', '임시 응답')] }));

  const progress = screen.getByRole('region', { name: '작업 기록' });
  const approval = screen.getByRole('region', { name: '승인 요청' });
  const liveRegion = screen.getByRole('region', { name: '실시간 응답 · 미확정' });
  const saved = screen.getByText('저장된 답변');
  const undo = screen.getByRole('button', { name: '되돌리기' });
  const choice = screen.getByRole('region', { name: '결정 질문' });
  const newsLink = screen.getByRole('link', { name: 'T-1 · 완료' });

  const ordered = [progress, approval, liveRegion, saved, undo, choice, newsLink];
  for (let i = 0; i < ordered.length - 1; i++) {
    expect(ordered[i].compareDocumentPosition(ordered[i + 1]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  }
});
