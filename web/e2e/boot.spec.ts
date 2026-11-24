import { expect, test } from './test';

test('opens the built console with fixture language and no CSP, network or console errors', async ({ context, page, baseURL }) => {
  if (!baseURL) throw new Error('Missing fixture origin');
  const origin = new URL(baseURL).origin;
  const external: string[] = [];
  const errors: string[] = [];
  const assetCaches: string[] = [];
  context.on('request', request => {
    if (new URL(request.url()).origin !== origin) external.push(request.url());
  });
  page.on('response', response => {
    if (new URL(response.url()).pathname.startsWith('/assets/')) {
      assetCaches.push(response.headers()['cache-control'] ?? '');
    }
  });
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(() => {
    const violations: string[] = [];
    Reflect.set(window, 'cspViolations', violations);
    document.addEventListener('securitypolicyviolation', event => violations.push(`${event.violatedDirective}: ${event.blockedURI}`));
  });
  const cdp = await context.newCDPSession(page);
  await cdp.send('Network.enable');
  const assetRequests = new Map<string, string>();
  let langStartedAt: number | undefined;
  let bundleFinishedAt: number | undefined;
  cdp.on('Network.requestWillBeSent', event => {
    const pathname = new URL(event.request.url).pathname;
    if (pathname === '/static/lang.js' && langStartedAt === undefined) langStartedAt = event.timestamp;
    if (pathname.startsWith('/assets/') && pathname.endsWith('.js')) assetRequests.set(event.requestId, pathname);
  });
  cdp.on('Network.loadingFinished', event => {
    if (assetRequests.has(event.requestId) && bundleFinishedAt === undefined) bundleFinishedAt = event.timestamp;
  });
  const language = page.waitForResponse(response => response.url() === `${origin}/static/lang.js`);
  const response = await page.goto('/');
  expect(response?.status()).toBe(200);
  expect(await response?.headerValue('content-security-policy')).toBe("default-src 'self'");
  expect(await response?.headerValue('cache-control')).toBe('no-store');
  expect((await language).ok()).toBe(true);
  const workspace = page.getByRole('main', { name: 'Goal 작업 공간', exact: true });
  await expect(workspace).toBeVisible();
  await expect(workspace.getByRole('region', { name: 'Goal 목록', exact: true })).toBeVisible();
  await expect(page.locator('#root > [role="status"]')).toHaveCount(0);
  await expect(page).toHaveTitle('Theora · 로컬 콘솔');
  await expect(page.locator('html')).toHaveAttribute('lang', 'ko');
  expect(langStartedAt).toBeDefined();
  expect(bundleFinishedAt).toBeDefined();
  expect(langStartedAt!).toBeLessThan(bundleFinishedAt!);
  expect(assetCaches.length).toBeGreaterThan(0);
  expect(assetCaches.every(value => value === 'public, max-age=31536000, immutable')).toBe(true);
  expect(await page.evaluate(() => Reflect.get(window, 'cspViolations'))).toEqual([]);
  expect(external).toEqual([]);
  expect(errors).toEqual([]);
});

test('preserves fixture plain-text reads and document navigation', async ({ request, page }) => {
  for (const [path, expected] of [
    ['/log/theora-uicheck-board/board-states', '보드 행의 상태 점과 라벨을 확인했다.'],
    ['/status', 'board-states'], ['/status/theora-uicheck-board', 'board-states'],
  ]) {
    const response = await request.get(path);
    expect(response.status(), path).toBe(200);
    expect(response.headers()['content-type'], path).toMatch(/^text\/plain\b/);
    expect(await response.text(), path).toContain(expected);
  }
  await page.goto('/usage');
  await expect(page.getByRole('banner').getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
});

test('forwards browser assets, API, streams and writes to the isolated fixture', async ({ page, request, baseURL }) => {
  const manifest = await request.get('/manifest.webmanifest');
  expect(manifest.ok()).toBe(true);
  const app = await manifest.json();
  expect(app.name).toBe('Theora');
  const icon = await request.get(app.icons[0].src);
  expect(icon.headers()['content-type']).toBe('image/png');
  const snapshot = await request.get('/api/snapshot');
  expect(snapshot.ok()).toBe(true);
  expect(await snapshot.text()).toContain('theora-uicheck-board');
  await page.goto('/');
  const base = await page.evaluate(() => new Promise<string>((resolve, reject) => {
    const stream = new EventSource('/events');
    stream.addEventListener('base', (event: MessageEvent<string>) => { stream.close(); resolve(event.data); });
    stream.onerror = () => { stream.close(); reject(new Error('Could not read fixture stream')); };
  }));
  expect(base).toContain('theora-uicheck-board');
  if (!baseURL) throw new Error('Missing fixture origin');
  // Invalid input reaches the real write handler without changing any setting.
  const accepted = await request.post('/settings/language', { data: {}, headers: { origin: baseURL } });
  expect(accepted.status()).toBe(400);
  const foreign = await request.post('/settings/language', { data: {}, headers: { origin: 'http://example.test' } });
  expect(foreign.status()).toBe(403);
});

test('language loading failure offers a keyboard recovery link', async ({ page }) => {
  await page.route('**/static/lang.js', route => route.abort());
  await page.goto('/');
  await expect(page.getByRole('alert')).toHaveText('오류');
  const recovery = page.getByRole('link', { name: '새로고침' });
  await page.keyboard.press('Tab');
  await expect(recovery).toBeFocused();
  await page.unroute('**/static/lang.js');
  const language = page.waitForResponse(response => new URL(response.url()).pathname === '/static/lang.js');
  await page.keyboard.press('Enter');
  expect((await language).ok()).toBe(true);
  const workspace = page.getByRole('main', { name: 'Goal 작업 공간', exact: true });
  await expect(workspace).toBeVisible();
  await expect(workspace.getByRole('region', { name: 'Goal 목록', exact: true })).toBeVisible();
});
