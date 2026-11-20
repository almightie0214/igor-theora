import type { APIRequestContext } from '@playwright/test';
import { expect, test } from './test';

type FixtureChat = {
  id: number;
  title?: string;
  pending_choice?: number;
};

type FixtureDetail = {
  chat: FixtureChat;
  turns: { id: number; decision?: { questions?: { title?: string }[] } }[];
};

async function findChoiceFixtureChat(request: APIRequestContext, questionTitle: string): Promise<{ chatId: number; sourceTurnId: number }> {
  const response = await request.get('/api/design');
  expect(response.ok()).toBe(true);
  const list = await response.json() as { chats: FixtureChat[] };
  for (const chat of list.chats) {
    if (!chat.pending_choice) continue;
    const detailResponse = await request.get(`/api/design/${chat.id}`);
    expect(detailResponse.ok()).toBe(true);
    const detail = await detailResponse.json() as FixtureDetail;
    const turn = detail.turns.find(item => item.id === chat.pending_choice);
    if (turn?.decision?.questions?.[0]?.title === questionTitle) {
      return { chatId: chat.id, sourceTurnId: chat.pending_choice };
    }
  }
  throw new Error(`Missing pending choice fixture chat for question: ${questionTitle}`);
}

test('answers a pending decision card through the fixture API, preserves note node across options, and persists after reload', async ({ page, request }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  const { chatId, sourceTurnId } = await findChoiceFixtureChat(request, '어떻게 진행할까요?');

  await page.goto(`/design/${chatId}`);
  const card = page.locator(`[data-choice="${sourceTurnId}"]`);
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

  const answerReply = page.waitForResponse(response =>
    new URL(response.url()).pathname === '/design/choice/answer' && response.request().method() === 'POST');
  await sendBtn.click();
  const reply = await answerReply;
  expect(reply.status()).toBe(200);
  const posted = reply.request().postDataJSON() as Record<string, unknown>;
  expect(posted).toMatchObject({
    chat: chatId,
    source_turn_id: sourceTurnId,
    accepts_choices: true,
    answers: [{ option_id: 'a', text: rawNote }, { option_id: 'x' }],
  });
  expect(typeof posted.request_id).toBe('string');

  await expect(card).toContainText('✓ 어떻게 진행할까요?: 첫째 —   초안에 반영해 주세요');
  await expect(card).toContainText('다음 줄');
  await expect(card).toContainText('✓ 두 번째 질문: 지금');
  await expect(card.getByRole('img', { name: '반영 중' })).toBeVisible();
  await expect(card.locator('input, textarea')).toHaveCount(0);

  await page.reload();
  const reloadedCard = page.locator(`[data-choice="${sourceTurnId}"]`);
  await expect(reloadedCard).toContainText('✓ 어떻게 진행할까요?: 첫째 —   초안에 반영해 주세요');
  await expect(reloadedCard).toContainText('✓ 두 번째 질문: 지금');
  await expect(reloadedCard.locator('input, textarea')).toHaveCount(0);
});

test('closes a pending decision card through the fixture API and keeps closed state after reload', async ({ page, request }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  const { chatId, sourceTurnId } = await findChoiceFixtureChat(request, '닫을 결정');

  await page.goto(`/design/${chatId}`);
  const card = page.locator(`[data-choice="${sourceTurnId}"]`);
  await expect(card).toBeVisible();

  const radio = card.getByRole('radio').first();
  await card.locator('[data-choice-option="a"]').click();
  await expect(radio).toBeChecked();

  const closeReply = page.waitForResponse(response =>
    new URL(response.url()).pathname === '/design/choice/close' && response.request().method() === 'POST');
  await card.getByRole('button', { name: '결정 카드 닫기', exact: true }).click();
  const reply = await closeReply;
  expect(reply.status()).toBe(200);
  expect(reply.request().postDataJSON()).toEqual({ chat: chatId, source_turn_id: sourceTurnId });

  await expect(card).toContainText('닫음');
  await expect(card.locator('time')).toHaveText(/^\d{2}:\d{2}$/);
  await expect(card.locator('input, textarea, button')).toHaveCount(0);

  await page.reload();
  const reloadedCard = page.locator(`[data-choice="${sourceTurnId}"]`);
  await expect(reloadedCard).toContainText('닫음');
  await expect(reloadedCard.locator('time')).toHaveText(/^\d{2}:\d{2}$/);
  await expect(reloadedCard.locator('input, textarea, button')).toHaveCount(0);
});
