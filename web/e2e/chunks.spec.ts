import { expect, test } from './test';

const isAsset = (url: string) => new URL(url).pathname.startsWith('/assets/');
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

  const nav = page.getByRole('navigation', { name: '탐색', exact: true });
  await nav.getByRole('button', { name: /엔진|상태 확인 불가/ }).click();
  await page.getByRole('menu', { name: /^(?:엔진|상태 확인 불가)/ }).getByRole('menuitem', { name: '사용량 자세히', exact: true }).click();
  await expect(page.getByRole('grid', { name: '상세 사용량', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  const added = [...jsAssets].filter(path => !initialJs.has(path));
  expect(added.length).toBeGreaterThan(0);
  expect(errors).toEqual([]);
});

test('navigates to preloaded screens after idle preload even when asset requests are aborted', async ({ page }) => {
  await page.addInitScript(() => {
    const realRequest = window.requestIdleCallback.bind(window);
    const pending = new Map<number, IdleRequestCallback>();
    let nextId = 1, released = false;
    window.requestIdleCallback = cb => {
      if (released) return realRequest(cb);
      const id = nextId++;
      pending.set(id, cb);
      return id;
    };
    window.cancelIdleCallback = id => { pending.delete(id); };
    Reflect.set(window, '__idlePending', () => pending.size);
    Reflect.set(window, '__releaseIdle', () => {
      released = true;
      const callbacks = [...pending.values()];
      pending.clear();
      callbacks.forEach(cb => realRequest(cb));
      return callbacks.length;
    });
  });

  const finishedAssets = new Set<string>();
  let inFlightAssets = 0;
  const errors: string[] = [];
  page.on('request', request => {
    if (isAsset(request.url())) inFlightAssets++;
  });
  page.on('requestfinished', request => {
    if (!isAsset(request.url())) return;
    finishedAssets.add(new URL(request.url()).pathname);
    inFlightAssets = Math.max(0, inFlightAssets - 1);
  });
  page.on('requestfailed', request => {
    if (isAsset(request.url())) inFlightAssets = Math.max(0, inFlightAssets - 1);
  });
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', error => errors.push(error.message));

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  await expect(page.getByRole('grid', { name: 'Task 보드', exact: true })).toBeVisible();
  await expect.poll(() => inFlightAssets).toBe(0);
  await expect.poll(() => page.evaluate(() => (Reflect.get(window, '__idlePending') as () => number)())).toBeGreaterThan(0);

  const initialAssets = new Set(finishedAssets);
  const released = await page.evaluate(() => (Reflect.get(window, '__releaseIdle') as () => number)());
  expect(released).toBeGreaterThan(0);

  const addedFinishedJs = () => [...finishedAssets].filter(path => path.endsWith('.js') && !initialAssets.has(path));
  // Wait for all 9 remaining screen chunks beyond /tasks to finish downloading and all /assets/ requests to settle.
  await expect.poll(() => addedFinishedJs().length).toBeGreaterThanOrEqual(9);
  await expect.poll(() => inFlightAssets).toBe(0);
  await page.evaluate(() => new Promise<void>(resolve => window.requestIdleCallback(() => resolve())));
  await expect.poll(() => inFlightAssets).toBe(0);

  await page.route('**/assets/**', route => route.abort());
  const nav = page.getByRole('navigation', { name: '탐색', exact: true });
  const openSideMenu = async () => {
    await nav.getByRole('button', { name: /엔진|상태 확인 불가/ }).click();
    return page.getByRole('menu', { name: /^(?:엔진|상태 확인 불가)/ });
  };

  await (await openSideMenu()).getByRole('menuitem', { name: '사용량 자세히', exact: true }).click();
  await expect(page.getByRole('grid', { name: '상세 사용량', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await nav.getByRole('link', { name: /^받은편지함(?: \d+)?$/ }).click();
  await expect(page.getByRole('region', { name: '받은편지함', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await (await openSideMenu()).getByRole('menuitem', { name: '설정', exact: true }).click();
  await expect(page.getByRole('navigation', { name: '설정 메뉴', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  expect(errors).toEqual([]);
});

test('direct /settings/theme loads graph component tokens in initial CSS before GraphScreen chunk loads', async ({ page }) => {
  await page.addInitScript(() => {
    window.requestIdleCallback = () => 1;
    window.cancelIdleCallback = () => {};
  });
  const errors: string[] = [];
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()); });
  page.on('pageerror', error => errors.push(error.message));

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/settings/theme');
  await expect(page.getByRole('heading', { name: '테마', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '그래프 노드', exact: true }).click();
  await page.getByRole('button', { name: '그래프 노드 · 배경', exact: true }).click();
  await expect(page.getByRole('button', { name: '공통 색 바꾸기', exact: true })).toBeVisible();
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

  await page.goto('/goal/G-1');
  await expect(page.getByRole('banner').getByRole('heading', { name: '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture', exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Goal 진행', exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await page.goto('/settings');
  await expect(page.getByRole('navigation', { name: '설정 메뉴', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: '계정' })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  expect(errors).toEqual([]);
});
