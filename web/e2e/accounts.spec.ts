import { expect, test } from './test';

test('opens account settings from the fixture server and walks the add-account key form without writing', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', request => {
    if (request.method() === 'POST') writes.push(new URL(request.url()).pathname);
  });
  await page.goto('/settings/accounts');
  await expect(page.getByRole('heading', { name: 'Provider 계정', exact: true })).toBeVisible();
  const grid = page.getByRole('grid', { name: 'Provider 계정', exact: true });
  await expect(grid).toBeVisible();
  // The fixture home has no saved accounts; the CLI providers still have their own band.
  await expect(grid.getByText('Claude Code CLI')).toBeVisible();

  await page.getByRole('button', { name: '계정 추가', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '계정 추가', exact: true });
  await expect(dialog).toBeVisible();
  const keyButton = dialog.getByRole('button', { name: 'Claude API 키', exact: true });
  await keyButton.focus();
  await page.keyboard.press('Enter');
  const keyDialog = page.getByRole('dialog', { name: 'Claude API 키', exact: true });
  await expect(keyDialog).toBeVisible();
  const input = keyDialog.getByLabel('API 키', { exact: true });
  await expect(input).toHaveAttribute('type', 'password');
  await input.fill('fixture-key');
  await keyDialog.getByRole('button', { name: 'API 키 보기', exact: true }).click();
  await expect(input).toHaveAttribute('type', 'text');
  await expect(input).toHaveValue('fixture-key');
  // Going back returns to the provider list with focus on the provider's key button.
  await keyDialog.getByRole('button', { name: '뒤로', exact: true }).click();
  const chooser = page.getByRole('dialog', { name: '계정 추가', exact: true });
  await expect(chooser).toBeVisible();
  await expect(chooser.getByRole('button', { name: 'Claude API 키', exact: true })).toBeFocused();
  await chooser.getByRole('button', { name: 'Claude API 키', exact: true }).click();
  await expect(keyDialog.getByLabel('API 키', { exact: true })).toHaveValue('');
  await page.setViewportSize({ width: 390, height: 300 });
  await keyDialog.getByRole('button', { name: '취소', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('button', { name: '계정 추가', exact: true })).toBeFocused();
  await page.getByRole('button', { name: '계정 추가', exact: true }).click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(writes).toEqual([]);
});
