import { expect, settingsTest } from './test';

settingsTest('chat settings are discoverable, keep edits through navigation and save the profile through the fixture API', async ({ page }) => {
  await page.goto('/settings/chat');
  const name = page.getByRole('textbox', { name: '이름', exact: true });
  await expect(name).toBeVisible(); await name.fill('나래');
  const nav = page.getByRole('navigation', { name: '설정 메뉴', exact: true });
  await nav.getByRole('link', { name: 'MCP', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'MCP', exact: true })).toBeVisible();
  await nav.getByRole('link', { name: '대화', exact: true }).click();
  await expect(name).toHaveValue('나래');
  const saved = page.waitForResponse(response => new URL(response.url()).pathname === '/settings/assistant' && response.request().method() === 'POST');
  await page.locator('#assistant-profile').getByRole('button', { name: '저장', exact: true }).click();
  expect((await saved).status()).toBe(200);
  await page.reload(); await expect(name).toHaveValue('나래');
  const command = page.getByRole('textbox', { name: '명령', exact: true });
  await command.fill('git "unclosed');
  await page.getByRole('button', { name: '규칙 추가', exact: true }).click();
  await expect(page.getByText('명령의 큰따옴표를 닫아 주세요.')).toBeVisible();
  await expect(command).toHaveValue('git "unclosed');
});
