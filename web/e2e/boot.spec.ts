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
  await expect(page.locator('#root [data-astryx-theme="neutral"]')).toHaveCount(1);
  await expect(page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('region', { name: 'Goal 목록', exact: true })).toBeVisible();
  await expect(workspace.getByRole('region', { name: 'Goal 목록', exact: true })).toHaveCount(0);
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
    ['/log/G-1/T-1', '보드 행의 상태 점과 라벨을 확인했다.'],
    ['/status', 'T-1'], ['/status/G-1', 'T-1'],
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
  expect(await snapshot.text()).toContain('G-1');
  await page.goto('/');
  const base = await page.evaluate(() => new Promise<string>((resolve, reject) => {
    const stream = new EventSource('/events');
    stream.addEventListener('base', (event: MessageEvent<string>) => { stream.close(); resolve(event.data); });
    stream.onerror = () => { stream.close(); reject(new Error('Could not read fixture stream')); };
  }));
  expect(base).toContain('G-1');
  if (!baseURL) throw new Error('Missing fixture origin');
  // Invalid input reaches the real write handler without changing any setting.
  const accepted = await request.post('/settings/language', { data: {}, headers: { origin: baseURL } });
  expect(accepted.status()).toBe(400);
  const foreign = await request.post('/settings/language', { data: {}, headers: { origin: 'http://example.test' } });
  expect(foreign.status()).toBe(403);
});

test('binds Astryx Theme tokens and rem sizing to the selected light and dark themes', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  const workspace = page.getByRole('main', { name: 'Goal 작업 공간', exact: true });
  await expect(workspace).toBeVisible();

  const readTokens = () => page.evaluate(() => {
    const wrapper = document.querySelector('#root [data-astryx-theme]');
    if (!wrapper) throw new Error('Missing Astryx Theme wrapper');
    const style = getComputedStyle(wrapper);
    const rootStyle = getComputedStyle(document.documentElement);
    const bodyStyle = getComputedStyle(document.body);
    const rootPx = Number.parseFloat(rootStyle.fontSize);
    const remPx = (name: string) => {
      const value = style.getPropertyValue(name).trim();
      return value.endsWith('rem') ? Number.parseFloat(value) * rootPx : Number.NaN;
    };
    return {
      theme: document.documentElement.dataset.theme ?? '',
      palette: document.documentElement.dataset.palette ?? '',
      rootFontSize: rootStyle.fontSize,
      bodyFontSize: bodyStyle.fontSize,
      textPrimary: style.getPropertyValue('--color-text-primary').trim(),
      theoraText: style.getPropertyValue('--text').trim(),
      bgSurface: style.getPropertyValue('--color-background-surface').trim(),
      theoraBg: style.getPropertyValue('--bg').trim(),
      radiusSm: style.getPropertyValue('--r-sm').trim(),
      radiusMd: style.getPropertyValue('--r-md').trim(),
      radiusLg: style.getPropertyValue('--r-lg').trim(),
      astryxRadiusInnerPx: remPx('--radius-inner'),
      astryxRadiusElementPx: remPx('--radius-element'),
      astryxRadiusContainerPx: remPx('--radius-container'),
    };
  });

  const chooseTheme = async (label: string) => {
    const nav = page.getByRole('navigation', { name: '탐색', exact: true });
    await nav.getByRole('button', { name: /엔진|상태 확인 불가/ }).click();
    const menu = page.getByRole('menu', { name: /^(?:엔진|상태 확인 불가)/ });
    await menu.getByRole('menuitem', { name: /^테마(?! 수정)/ }).click();
    await menu.getByRole('menuitemradio', { name: label, exact: true }).click();
    await expect(menu).toBeHidden();
  };

  await chooseTheme('기본 라이트');
  const light = await readTokens();
  expect(light).toMatchObject({
    theme: 'light',
    palette: 'light',
    rootFontSize: '16px',
    bodyFontSize: '14px',
    radiusSm: '6px',
    radiusMd: '10px',
    radiusLg: '12px',
    astryxRadiusInnerPx: 6,
    astryxRadiusElementPx: 10,
    astryxRadiusContainerPx: 12,
  });
  expect(light.textPrimary).not.toBe('');
  expect(light.bgSurface).not.toBe('');
  expect(light.textPrimary).toBe(light.theoraText);
  expect(light.bgSurface).toBe(light.theoraBg);

  await chooseTheme('기본 다크');
  const dark = await readTokens();
  expect(dark).toMatchObject({
    theme: 'dark',
    palette: 'dark',
    rootFontSize: '16px',
    bodyFontSize: '14px',
  });
  expect(dark.textPrimary).toBe(dark.theoraText);
  expect(dark.bgSurface).toBe(dark.theoraBg);
  expect(dark.bgSurface).not.toBe(light.bgSurface);
  expect(dark.textPrimary).not.toBe(light.textPrimary);
});

test('keeps Theora inherited paragraph and secondary text styles under root Astryx neutral Theme', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/task/G-1/T-1?tab=goal');
  const paragraph = page.locator('.surface-markdown p').filter({ hasText: 'uicheck fixture board' }).first();
  await expect(paragraph).toBeVisible();

  const readTypography = () => paragraph.evaluate(mdParagraph => {
    const wrapper = document.querySelector('#root [data-astryx-theme="neutral"]');
    if (!wrapper) throw new Error('Missing neutral Theme wrapper');
    const mdStyle = getComputedStyle(mdParagraph);

    const probeHost = document.createElement('div');
    const system = document.createElement('div');
    system.className = 'chat-system';
    const systemP = document.createElement('p');
    systemP.textContent = 'system';
    const systemSmall = document.createElement('small');
    systemSmall.textContent = 'meta';
    system.append(systemP, systemSmall);
    const astryxBody = document.createElement('span');
    astryxBody.className = 'astryx-text';
    astryxBody.dataset.type = 'body';
    astryxBody.textContent = 'astryx';
    probeHost.append(system, astryxBody);
    wrapper.append(probeHost);
    try {
      const systemStyle = getComputedStyle(system);
      const systemPStyle = getComputedStyle(systemP);
      const systemSmallStyle = getComputedStyle(systemSmall);
      const astryxStyle = getComputedStyle(astryxBody);
      return {
        mdFontSize: mdStyle.fontSize,
        mdLineHeight: mdStyle.lineHeight,
        systemColor: systemStyle.color,
        systemFontSize: systemStyle.fontSize,
        systemPColor: systemPStyle.color,
        systemPFontSize: systemPStyle.fontSize,
        systemSmallColor: systemSmallStyle.color,
        astryxBodySize: astryxStyle.fontSize,
        astryxBodyLineHeight: astryxStyle.lineHeight,
      };
    } finally {
      probeHost.remove();
    }
  });

  const got = await readTypography();
  expect(got.mdFontSize).toBe('14px');
  expect(got.mdLineHeight).toBe('23px');
  expect(got.systemFontSize).toBe('12px');
  expect(got.systemPFontSize).toBe(got.systemFontSize);
  expect(got.systemPColor).toBe(got.systemColor);
  expect(got.systemSmallColor).toBe(got.systemColor);
  expect(got.astryxBodySize).toBe('14px');
  expect(Number.parseFloat(got.astryxBodyLineHeight)).toBeCloseTo(20, 1);
});

test('renders no browser-default link colors or idle underlines across core console screens', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const routes: readonly { path: string; ready: () => Promise<void> }[] = [
    {
      path: '/goal/G-1',
      ready: async () => {
        await expect(page.getByRole('region', { name: 'Goal 진행', exact: true }).getByRole('link', { name: 'T-1', exact: true })).toBeVisible();
      },
    },
    {
      path: '/design',
      ready: async () => {
        await expect(page.getByRole('textbox', { name: '메시지 (32 KiB)', exact: true })).toBeEnabled();
      },
    },
    {
      path: '/task/G-1/T-1',
      ready: async () => {
        await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
      },
    },
    {
      path: '/inbox',
      ready: async () => {
        await expect(page.getByRole('region', { name: '받은편지함', exact: true })).toBeVisible();
      },
    },
    {
      path: '/tasks',
      ready: async () => {
        await expect(page.getByRole('grid', { name: 'Task 보드' }).getByRole('row').filter({ has: page.locator('[data-board-key]') }).first()).toBeVisible();
      },
    },
  ];

  for (const route of routes) {
    await page.goto(route.path);
    await route.ready();
    await page.mouse.move(0, 0);
    const result = await page.evaluate(() => {
      const defaults = new Set(['rgb(0, 0, 238)', 'rgb(85, 26, 139)']);
      const offending: Array<{ href: string; text: string; color: string; decoration: string }> = [];
      let visibleCount = 0;
      for (const link of document.querySelectorAll('a')) {
        if (!link.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) continue;
        const rect = link.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) continue;
        visibleCount++;
        const style = getComputedStyle(link);
        const underlined = style.textDecorationLine.split(/\s+/).includes('underline');
        if (defaults.has(style.color) || underlined) {
          offending.push({
            href: link.getAttribute('href') ?? '',
            text: (link.textContent ?? '').trim(),
            color: style.color,
            decoration: style.textDecorationLine,
          });
        }
      }
      return { visibleCount, offending };
    });
    expect(result.visibleCount, `${route.path} should render visible links`).toBeGreaterThan(0);
    expect(result.offending, `${route.path} should have no default-colored or underlined links`).toEqual([]);
  }
});
