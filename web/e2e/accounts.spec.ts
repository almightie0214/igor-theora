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

test('shows agy account windows and completes terminal login using isolated API responses on the fixture shell', async ({ page, request }) => {
  const snapshot = await (await request.get('/api/snapshot')).json();
  const settings = await (await request.get('/api/settings')).json();
  const writes: { path: string; body: unknown }[] = [];
  let adding = false;
  let accounts = ['first@example.test', 'second@example.test'].map((name, index) => ({
    provider: 'agy', key: index ? 'agy-2' : 'agy', name, rank: index + 1, connected: true, tracked: true, active: index === 0,
  }));
  const labels = ['1주 · Gemini', '5h · Gemini', '1주 · Claude/GPT', '5h · Claude/GPT'];
  // Only agy transport is doubled: language, assets and the surrounding app use the fixture server.
  await page.route('**/events*', async route => {
    const providers = snapshot.providers.map((provider: { id: string }) => provider.id === 'agy'
      ? { ...provider, accounts: true, adding, connected: true } : provider);
    const base = { sources: [{ project: snapshot.project.id, current: true, after: 0, snapshot: { ...snapshot, providers } }] };
    await route.fulfill({ contentType: 'text/event-stream', body: `retry: 60000\nevent: base\ndata: ${JSON.stringify(base)}\n\n` });
  });
  await page.route('**/api/settings*', async route => {
    if (new URL(route.request().url()).pathname !== '/api/settings') { await route.continue(); return; }
    await route.fulfill({ json: { ...settings, accounts } });
  });
  await page.route('**/api/quotas*', route => route.fulfill({ json: accounts.map(account => ({
    provider: 'agy', key: account.key, tracked: true, observed_at: '2026-01-01T00:00:00Z',
    windows: labels.map((label, index) => ({ label, label_text: label, used_percent: 10 * (index + 1), resets_at: '2099-01-01T00:00:00Z' })),
  })) }));
  await page.route('**/provider/cli/*', async route => {
    const path = new URL(route.request().url()).pathname;
    writes.push({ path, body: route.request().postDataJSON() });
    adding = path.endsWith('/add');
    if (path.endsWith('/adopt')) accounts = [...accounts.map(account => ({ ...account, active: false })), {
      provider: 'agy', key: 'agy-3', name: 'third@example.test', rank: 3, connected: true, tracked: true, active: true,
    }];
    await route.fulfill({ json: adding ? { command: 'agy' } : { key: 'agy-3', email: 'third@example.test' } });
  });
  await page.goto('/settings/accounts');
  const grid = page.getByRole('grid', { name: 'Provider 계정', exact: true });
  const first = grid.getByRole('row', { name: /first@example.test/ });
  await expect(first).toBeVisible();
  await expect(first.getByText('사용 중', { exact: true })).toBeVisible();
  await expect(grid.getByText('사용 중', { exact: true })).toHaveCount(1);
  for (const label of labels) await expect(first.getByRole('button', { name: label, exact: true })).toBeVisible();
  await expect(first.getByRole('button', { name: '다시 로그인', exact: true })).toHaveCount(0);
  await grid.getByRole('button', { name: '추가', exact: true }).click();
  const notice = page.getByText('터미널에서 agy를 실행해 로그인한 뒤 로그인 완료를 누르세요.', { exact: true });
  await expect(notice).toBeVisible();
  // The persisted server adding state restores the instruction after reopening the page.
  await page.reload();
  await expect(notice).toBeVisible();
  await page.getByRole('button', { name: '로그인 완료', exact: true }).click();
  await expect(grid.getByRole('row', { name: /third@example.test/ })).toBeVisible();
  await expect(notice).toHaveCount(0);
  expect(writes).toEqual([
    { path: '/provider/cli/add', body: { provider: 'agy' } },
    { path: '/provider/cli/adopt', body: { provider: 'agy' } },
  ]);
});
