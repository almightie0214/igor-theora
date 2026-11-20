import { expect, test } from './test';

test('opens chat menu, validates scope against fixture server, restores focus, and moves reading into phone menu', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.goto('/design/1');

  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  await expect(conversation).toBeVisible();
  await expect(conversation).toContainText('누적 사용량');

  // Keyboard open + Escape restores focus to the chat menu trigger.
  const menuButton = conversation.getByRole('button', { name: '대화 메뉴', exact: true });
  await menuButton.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu', { name: '대화 메뉴', exact: true });
  await expect(menu).toBeVisible();
  await expect(menu.getByRole('menuitem')).toHaveText(['설정', '압축', '초기화', '삭제']);
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(menuButton).toBeFocused();

  // Scope dialog submits to the real fixture server, retains rejected input on 400, and restores focus on cancel.
  await menuButton.click();
  await page.getByRole('menuitem', { name: '설정', exact: true }).click();
  const scopeDialog = page.getByRole('dialog', { name: '대화 설정', exact: true });
  await expect(scopeDialog).toBeVisible();
  const folders = scopeDialog.getByRole('textbox', { name: '작업 폴더 (한 줄에 하나)', exact: true });
  await expect(folders).not.toHaveValue('');
  await folders.fill('relative/invalid-folder');
  await scopeDialog.getByRole('button', { name: '저장', exact: true }).click();
  await expect(scopeDialog.getByRole('alert')).toBeVisible();
  await expect(folders).toHaveValue('relative/invalid-folder');
  await scopeDialog.getByRole('button', { name: '취소', exact: true }).click();
  await expect(scopeDialog).toBeHidden();
  await expect(menuButton).toBeFocused();

  // Reset confirmation dialog opens and cancels cleanly via Escape.
  await menuButton.click();
  await page.getByRole('menuitem', { name: '초기화', exact: true }).click();
  const resetDialog = page.getByRole('dialog', { name: '대화 초기화', exact: true });
  await expect(resetDialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(resetDialog).toBeHidden();
  await expect(menuButton).toBeFocused();

  // Phone layout moves cumulative usage into the chat menu reading block and keeps keyboard focus flow intact.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(conversation).not.toContainText('누적 사용량');
  await menuButton.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByText(/누적 사용량 · 입력/)).toBeVisible();
  await expect(page.getByRole('menuitem', { name: '설정', exact: true })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menuButton).toBeFocused();
});

test('shows fixture draft seat and retains the conversation across medium tab switches without extra reads', async ({ page }) => {
  let detailReads = 0;
  page.on('request', request => { if (/\/api\/design\/1(?:\?|$)/.test(request.url())) detailReads++; });

  await page.setViewportSize({ width: 1200, height: 800 });
  await page.goto('/design/1');

  const draftPane = page.getByRole('region', { name: '초안', exact: true });
  await expect(draftPane).toBeVisible();
  await expect(draftPane).toContainText('설계자가 초안을 저장하면 여기에 보입니다.');

  // Narrowing to medium viewport switches between 진행(초안) and 대화 tabs without re-fetching detail.
  await page.setViewportSize({ width: 900, height: 768 });
  const conversation = page.getByRole('region', { name: 'Goal 대화', exact: true });
  await page.getByRole('tab', { name: '진행', exact: true }).click();
  await expect(draftPane).toBeVisible();
  await page.getByRole('tab', { name: '대화', exact: true }).click();
  await expect(conversation).toBeVisible();
  await expect(conversation.getByRole('button', { name: '대화 메뉴', exact: true })).toBeVisible();
  expect(detailReads).toBe(1);
});
