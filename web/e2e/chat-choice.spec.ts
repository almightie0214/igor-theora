import type { Page } from '@playwright/test';
import { expect, test } from './test';

const multiDecision = {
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

async function routeAnswerFlow(page: Page) {
  const answerPosts: Record<string, unknown>[] = [];
  let answered = false;
  let answerText = '';

  await page.route('**/api/design/1*', async route => {
    const response = await route.fetch();
    const detail = await response.json() as {
      chat: Record<string, unknown>;
      turns: Record<string, unknown>[];
      drafts: unknown[];
    };
    const baseTurn = {
      id: 70,
      text: '설계 방향을 정해 주세요.',
      created_at: '2026-10-17T00:00:00Z',
      answer: '아래 선택지에서 골라 주세요.',
      answered_at: '2026-10-17T00:01:00Z',
      delivery: 'done',
      decision: multiDecision,
    };
    detail.chat.pending_choice = answered ? 0 : 70;
    detail.turns = answered
      ? [
        baseTurn,
        {
          id: 71,
          kind: 'answer',
          source_turn_id: 70,
          text: answerText,
          created_at: '2026-10-17T00:02:00Z',
          delivery: 'ready',
        },
      ]
      : [baseTurn];
    await route.fulfill({ response, json: detail });
  });

  await page.route('**/design/choice/answer*', async route => {
    const body = route.request().postDataJSON() as {
      answers: { option_id: string; text?: string }[];
    } & Record<string, unknown>;
    answerPosts.push(body);
    answered = true;
    const [first, second] = body.answers;
    answerText = `어떻게 진행할까요?: 첫째${first.text ? ` — ${first.text.replaceAll('\n', '\n  ')}` : ''}\n두 번째 질문: ${second.option_id === 'x' ? '지금' : '나중'}`;
    await route.fulfill({ json: { chat: 1, turn: 71 } });
  });

  return answerPosts;
}

test('answers a pending decision card across questions, preserves note node across option switches, and updates to answered state', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  const answerPosts = await routeAnswerFlow(page);

  await page.goto('/design/1');
  const card = page.getByRole('region', { name: '결정 질문', exact: true });
  await expect(card).toBeVisible();

  const q0 = card.locator('[data-choice-question="0"]');
  const q1 = card.locator('[data-choice-question="1"]');
  const radios0 = q0.getByRole('radio');
  await expect(radios0).toHaveCount(2);
  await expect(radios0.nth(0)).toHaveAttribute('value', 'a');
  await expect(q0.locator('[data-choice-note]')).toHaveCount(0);

  await q0.locator('[data-choice-option="a"]').click();
  await expect(radios0.nth(0)).toBeChecked();
  const note = q0.getByRole('textbox', { name: '덧붙이기 (선택)', exact: true });
  await expect(note).toBeVisible();
  const rawNote = '  초안에 반영해 주세요\n다음 줄  ';
  await note.fill(rawNote);
  await note.evaluate((el: HTMLTextAreaElement) => {
    (window as unknown as { __choiceNoteRef?: HTMLTextAreaElement }).__choiceNoteRef = el;
    el.focus();
    el.setSelectionRange(2, 6, 'backward');
  });

  await q0.locator('[data-choice-option="b"]').click();
  await expect(radios0.nth(1)).toBeChecked();
  const afterSwitch = await q0.locator('[data-choice-note]').evaluate((el: HTMLTextAreaElement) => ({
    sameNode: el === (window as unknown as { __choiceNoteRef?: HTMLTextAreaElement }).__choiceNoteRef,
    value: el.value,
    start: el.selectionStart,
    end: el.selectionEnd,
    direction: el.selectionDirection,
    insideOptionB: Boolean(el.closest('[data-choice-option-box="b"]')),
  }));
  expect(afterSwitch).toEqual({
    sameNode: true,
    value: rawNote,
    start: 2,
    end: 6,
    direction: 'backward',
    insideOptionB: true,
  });

  await q0.locator('[data-choice-option="a"]').click();
  await note.focus();
  await page.keyboard.press('End');
  await page.keyboard.press('Enter');
  await expect(q0.getByRole('button', { name: '어떻게 진행할까요?' })).toHaveAttribute('aria-expanded', 'true');
  await note.fill(rawNote);
  await page.keyboard.press('Control+Enter');

  const head0 = q0.getByRole('button', { name: '✓ 어떻게 진행할까요?: 첫째' });
  const head1 = q1.getByRole('button', { name: '두 번째 질문' });
  await expect(head0).toHaveAttribute('aria-expanded', 'false');
  await expect(head1).toHaveAttribute('aria-expanded', 'true');
  await expect(head1).toBeFocused();

  await q1.locator('[data-choice-option="x"]').click();
  await expect(q1.getByRole('radio').nth(0)).toBeChecked();
  await q1.getByRole('textbox', { name: '덧붙이기 (선택)', exact: true }).fill(' \n\t ');
  const sendBtn = q1.getByRole('button', { name: '선택 보내기 (Ctrl+Enter)', exact: true });
  await expect(sendBtn).toHaveText('선택 보내기');
  await sendBtn.click();

  await expect.poll(() => answerPosts.length).toBe(1);
  expect(answerPosts[0]).toMatchObject({
    chat: 1,
    source_turn_id: 70,
    accepts_choices: true,
    answers: [{ option_id: 'a', text: rawNote }, { option_id: 'x' }],
  });
  expect(typeof answerPosts[0].request_id).toBe('string');

  await expect(card).toContainText('✓ 어떻게 진행할까요?: 첫째');
  await expect(card).toContainText('✓ 두 번째 질문: 지금');
  await expect(card.getByRole('img', { name: '반영 중' })).toBeVisible();
  await expect(card.locator('input, textarea')).toHaveCount(0);
});

test('keeps selection on close failure and converges to closed state on 200 close', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  const closePosts: Record<string, unknown>[] = [];
  let closed = false;

  await page.route('**/api/design/1*', async route => {
    const response = await route.fetch();
    const detail = await response.json() as {
      chat: Record<string, unknown>;
      turns: Record<string, unknown>[];
      drafts: unknown[];
    };
    detail.chat.pending_choice = closed ? 0 : 75;
    detail.turns = [{
      id: 75,
      text: '닫을 질문',
      created_at: '2026-10-17T00:00:00Z',
      answer: '선택해 주세요.',
      answered_at: '2026-10-17T00:01:00Z',
      delivery: 'done',
      ...(closed ? { choice_closed_at: '2026-10-17T00:05:00Z' } : {}),
      decision: {
        questions: [{
          title: '닫을 결정',
          options: [{ id: 'a', label: '하나' }],
        }],
      },
    }];
    await route.fulfill({ response, json: detail });
  });

  await page.route('**/design/choice/close*', async route => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    closePosts.push(body);
    if (closePosts.length === 1) {
      await route.fulfill({ status: 503, json: { error: '닫기 저장 실패' } });
      return;
    }
    closed = true;
    await route.fulfill({ json: { chat: 1 } });
  });

  await page.goto('/design/1');
  const card = page.getByRole('region', { name: '결정 질문', exact: true });
  await expect(card).toBeVisible();

  const radio = card.getByRole('radio').first();
  await card.locator('[data-choice-option="a"]').click();
  await expect(radio).toBeChecked();

  const closeBtn = card.getByRole('button', { name: '결정 카드 닫기', exact: true });
  await closeBtn.click();
  await expect(card.getByRole('alert')).toHaveText('닫기 저장 실패');
  await expect(radio).toBeChecked();
  await expect(closeBtn).toBeEnabled();

  await closeBtn.click();
  await expect.poll(() => closePosts.length).toBe(2);
  expect(closePosts[1]).toEqual({ chat: 1, source_turn_id: 75 });
  await expect(card).toContainText('닫음');
  await expect(card.locator('time')).toHaveText(/^\d{2}:\d{2}$/);
  await expect(card.locator('input, textarea, button')).toHaveCount(0);
});
