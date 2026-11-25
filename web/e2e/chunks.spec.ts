import { expect, test } from './test';

const isJsAsset = (url: string) => {
  const pathname = new URL(url).pathname;
  return pathname.startsWith('/assets/') && pathname.endsWith('.js');
};

test('loads an unloaded screen chunk on navigation before idle preload', async ({ page }) => {
  await page.addInitScript(() => {
    // Hold idle preloading until this test finishes checking on-demand chunk loading.
    window.requestIdleCallback = () => 1;
    window.cancelIdleCallback = () => {};
  });
  const jsAssets = new Set<string>();
  const errors: string[] = [];
  page.on('request', request => { if (isJsAsset(request.url())) jsAssets.add(new URL(request.url()).pathname); });
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', error => errors.push(error.message));

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  await expect(page.getByRole('grid', { name: 'Task 보드', exact: true })).toBeVisible();
  const initialJs = new Set(jsAssets);

  await page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('link', { name: '사용량', exact: true }).click();
  await expect(page.getByRole('grid', { name: '상세 사용량', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  const added = [...jsAssets].filter(path => !initialJs.has(path));
  expect(added.length).toBeGreaterThan(0);
  expect(errors).toEqual([]);
});

test('navigates to preloaded screens after idle preload even when asset requests are aborted', async ({ page }) => {
  const jsAssets = new Set<string>();
  let inFlight = 0;
  const errors: string[] = [];
  page.on('request', request => {
    if (!isJsAsset(request.url())) return;
    jsAssets.add(new URL(request.url()).pathname);
    inFlight++;
  });
  page.on('requestfinished', request => { if (isJsAsset(request.url())) inFlight = Math.max(0, inFlight - 1); });
  page.on('requestfailed', request => { if (isJsAsset(request.url())) inFlight = Math.max(0, inFlight - 1); });
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', error => errors.push(error.message));

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  await expect(page.getByRole('grid', { name: 'Task 보드', exact: true })).toBeVisible();

  await page.evaluate(() => new Promise<void>(resolve => {
    if (typeof window.requestIdleCallback === 'function') window.requestIdleCallback(() => resolve());
    else resolve();
  }));
  await expect.poll(() => ({ count: jsAssets.size, inFlight })).toEqual({ count: expect.any(Number), inFlight: 0 });
  await expect.poll(() => jsAssets.size).toBeGreaterThanOrEqual(8);
  await expect.poll(() => inFlight).toBe(0);

  await page.route('**/assets/**', route => route.abort());
  const nav = page.getByRole('navigation', { name: '탐색', exact: true });

  await nav.getByRole('link', { name: '사용량', exact: true }).click();
  await expect(page.getByRole('grid', { name: '상세 사용량', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await nav.getByRole('link', { name: '프로젝트', exact: true }).click();
  await expect(page.getByRole('grid', { name: '프로젝트', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await nav.getByRole('link', { name: '설정', exact: true }).click();
  await expect(page.getByRole('navigation', { name: '설정 메뉴', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  expect(errors).toEqual([]);
});

test('direct entry to /design/1, /goal/<id> and /settings renders each screen', async ({ page }) => {
  const errors: string[] = [];
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', error => errors.push(error.message));

  await page.setViewportSize({ width: 1440, height: 900 });

  await page.goto('/design/1');
  await expect(page.getByRole('region', { name: 'Goal 대화', exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: '내용', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await page.goto('/goal/theora-uicheck-board');
  const progress = page.getByRole('region', { name: 'Goal 진행', exact: true });
  await expect(progress.getByRole('heading', { name: '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await page.goto('/settings');
  await expect(page.getByRole('navigation', { name: '설정 메뉴', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: '계정' })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  expect(errors).toEqual([]);
});
