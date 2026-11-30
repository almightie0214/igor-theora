import { expect, test } from './test';

test('new Goal conversation renders one centered 760px chat pane with bottom composer and no tabs across widths', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/design');
  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  const input = page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true });
  await expect(conversation).toBeVisible();
  await expect(input).toBeEnabled();
  await expect(page.getByRole('region', { name: '초안', exact: true })).toHaveCount(0);
  await expect(page.getByRole('tablist')).toHaveCount(0);
  await expect(page.getByRole('tab')).toHaveCount(0);

  const mainBox = await page.locator('main.workspace-screen').boundingBox();
  const chatBox = await conversation.boundingBox();
  const composeBox = await conversation.locator('.chat-compose-seat').boundingBox();
  const inputBox = await input.boundingBox();
  expect(mainBox).not.toBeNull();
  expect(chatBox).not.toBeNull();
  expect(composeBox).not.toBeNull();
  expect(inputBox).not.toBeNull();

  expect(Math.abs(chatBox!.width - 760)).toBeLessThanOrEqual(1);
  const leftGap = chatBox!.x - mainBox!.x;
  const rightGap = (mainBox!.x + mainBox!.width) - (chatBox!.x + chatBox!.width);
  expect(leftGap).toBeGreaterThan(0);
  expect(Math.abs(leftGap - rightGap)).toBeLessThanOrEqual(1);
  expect(Math.abs(chatBox!.height - mainBox!.height)).toBeLessThanOrEqual(1);

  expect(composeBox!.x).toBeGreaterThanOrEqual(chatBox!.x - 1);
  expect(composeBox!.x + composeBox!.width).toBeLessThanOrEqual(chatBox!.x + chatBox!.width + 1);
  expect(Math.abs((chatBox!.y + chatBox!.height) - (composeBox!.y + composeBox!.height))).toBeLessThanOrEqual(2);
  expect(inputBox!.x).toBeGreaterThanOrEqual(chatBox!.x - 1);
  expect(inputBox!.x + inputBox!.width).toBeLessThanOrEqual(chatBox!.x + chatBox!.width + 1);
  expect(inputBox!.y).toBeGreaterThan(chatBox!.y + chatBox!.height / 2);

  await page.setViewportSize({ width: 900, height: 700 });
  await expect(conversation).toBeVisible();
  await expect(page.getByRole('region', { name: '초안', exact: true })).toHaveCount(0);
  await expect(page.getByRole('tablist')).toHaveCount(0);

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(conversation).toBeVisible();
  await expect(input).toBeVisible();
  await expect(page.getByRole('region', { name: '초안', exact: true })).toHaveCount(0);
  await expect(page.getByRole('tablist')).toHaveCount(0);
  await expect(page.getByRole('tab')).toHaveCount(0);
});

test('phone new conversation and existing unlinked conversation use the workspace list and Back', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/design/1');
  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  await expect(conversation).toBeVisible();
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  const list = page.getByRole('region', { name: 'Goal 목록', exact: true });
  await expect(list).toBeVisible(); await expect(conversation).toBeHidden();
  await list.getByRole('button', { name: '새 Goal 대화', exact: true }).click();
  await expect(page).toHaveURL(/\/design\?/);
  await expect(conversation).toBeVisible();
  await expect(page.getByRole('region', { name: '초안', exact: true })).toHaveCount(0);
  await expect(page.getByRole('tablist')).toHaveCount(0);
  await expect(page.getByRole('tab')).toHaveCount(0);
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  await expect(list).toBeVisible();
});
