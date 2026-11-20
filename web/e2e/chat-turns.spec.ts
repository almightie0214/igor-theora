import { expect, test } from './test';

test('renders fixture conversation bubbles, delivery status, copy toast, and queued actions', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.goto('/design/1');
  const thread = page.getByRole('region', { name: '내용', exact: true });
  await expect(thread).toBeVisible();

  const firstTurn = thread.locator('[data-thread-turn]').first();
  await expect(firstTurn).toContainText('보드 화면에서 상태 점만 있는 행과 두 줄로 꺾인 헤더를 확인해 달라.');
  await expect(firstTurn.locator('time').first()).toHaveText(/^\d{2}:\d{2}$/);
  await expect(thread.locator('.chat-date').first()).toHaveText(/^\d{4}-\d{2}-\d{2}$/);

  const delivery = firstTurn.getByRole('img', { name: '반영 중' });
  await expect(delivery).toBeVisible();
  await delivery.focus();
  await expect(page.getByRole('tooltip')).toHaveText('반영 중');

  await firstTurn.getByRole('button', { name: '복사', exact: true }).click();
  await expect(page.getByRole('region', { name: '알림' })).toContainText('복사됨');

  const secondTurn = thread.locator('[data-thread-turn]').nth(1);
  await expect(secondTurn).toContainText('설정 화면의 이모지 아이콘 자리도 같은 기준으로 봐 달라.');
  await expect(secondTurn.getByRole('group', { name: '대기 메시지 동작' })).toBeVisible();
  await expect(secondTurn.getByRole('button', { name: /끼어들기|지금 보내기/ })).toBeVisible();
  await expect(secondTurn.getByRole('button', { name: '취소', exact: true })).toBeVisible();
});

test('interleaves Goal Task progress news with formatted local time and date divider', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.goto('/goal/theora-uicheck-board');
  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  await expect(conversation).toBeVisible();
  const newsLink = conversation.getByRole('link', { name: /병합을 마친 행이 완료 상태로 보이는지 확인하는 두 번째 Task 제목.*완료/ });
  await expect(newsLink).toBeVisible();
  await expect(newsLink).toHaveAttribute('href', /\/task\/theora-uicheck-board\/merged-row/);
  await expect(conversation.locator('.chat-task-news time').first()).toHaveText(/^\d{2}:\d{2}$/);
  await expect(conversation.locator('.chat-date').first()).toHaveText(/^\d{4}-\d{2}-\d{2}$/);
});
