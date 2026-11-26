import { expect, settingsTest } from './test';

settingsTest('chat settings autosave without save buttons and persist across reloads', async ({ page }) => {
  await page.goto('/settings/chat');
  const name = page.getByRole('textbox', { name: '이름', exact: true });
  await expect(name).toBeVisible();
  await expect(page.locator('#assistant-profile').getByRole('button', { name: '저장', exact: true })).toHaveCount(0);
  await expect(page.locator('#assistant-profile').getByRole('button', { name: '취소', exact: true })).toHaveCount(0);
  await name.fill('나래');
  const saved = page.waitForResponse(response => new URL(response.url()).pathname === '/settings/assistant' && response.request().method() === 'POST');
  await name.press('Enter');
  expect((await saved).status()).toBe(200);
  const nav = page.getByRole('navigation', { name: '설정 메뉴', exact: true });
  await nav.getByRole('link', { name: 'MCP', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'MCP', exact: true })).toBeVisible();
  await nav.getByRole('link', { name: '대화', exact: true }).click();
  await expect(name).toHaveValue('나래');
  await page.reload();
  await expect(name).toHaveValue('나래');
  const rules = page.locator('#assistant-rules');
  const command = rules.getByRole('textbox', { name: '명령', exact: true });
  await command.fill('git "unclosed');
  await rules.getByRole('button', { name: '규칙 추가', exact: true }).click();
  await expect(rules.getByText('명령의 큰따옴표를 닫아 주세요.')).toBeVisible();
  await expect(command).toHaveValue('git "unclosed');
  await rules.getByRole('button', { name: '취소', exact: true }).click();
  await expect(command).toHaveValue('');
});
