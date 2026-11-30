import type { Locator, Page } from '@playwright/test';
import { expect, test } from './test';

async function assertSelectedWarnBadge(page: Page, nav: Locator) {
  await page.evaluate(() => {
    for (const key of ['--p-side-bg', '--p-side-line', '--p-nav-on-bg', '--p-nav-on-text', '--p-nav-on-line']) {
      document.documentElement.style.removeProperty(key);
    }
  });
  await nav.getByRole('button', { name: /엔진|상태 확인 불가/ }).click();
  const menu = page.getByRole('menu', { name: /^(?:엔진|상태 확인 불가)/ });
  await menu.getByRole('menuitem', { name: /^테마(?! 수정)/ }).click();
  await menu.getByRole('menuitemradio', { name: '심해', exact: true }).click();
  await expect(menu).toBeHidden();
  const attention = nav.getByRole('link', { name: '답이 필요함 99' });
  await attention.click();
  await expect(attention).toHaveAttribute('aria-current', 'page');
  const colors = await attention.evaluate(link => {
    const badge = link.querySelector<HTMLElement>('.shell-rail-count[data-tone="warn"]')!;
    const badgeStyle = getComputedStyle(badge);
    return {
      palette: document.documentElement.dataset.palette ?? '',
      linkColor: getComputedStyle(link).color,
      badgeColor: badgeStyle.color,
      badgeBg: badgeStyle.backgroundColor,
    };
  });
  expect(colors.palette).toBe('deep-sea');
  expect(colors.linkColor).toBe('rgb(255, 255, 255)');
  expect(colors.badgeColor).toBe('rgb(255, 255, 255)');
  expect(colors.badgeBg).not.toBe('rgba(0, 0, 0, 0)');
}

async function mockCountedSidebar(page: Page) {
  await page.route('**/api/design*', route => route.fulfill({ json: { projects: [{ id: 'demo', name: 'Demo' }], chats: [] } }));
  await page.route('**/events*', route => {
    const inbox = Array.from({ length: 12 }, (_, index) => ({ kind: 'failure_choice', goal: `g${index + 1}`, key: `f${index + 1}` }));
    const tasks = Array.from({ length: 87 }, (_, index) => ({
      id: `T-${index + 1}`, goal: `G-${index + 1}`, title: `Blocked ${index + 1}`, status: 'blocked', human_questions: [{ seq: index + 1 }],
    }));
    const payload = JSON.stringify({
      sources: [{
        project: 'demo', current: true, after: 1,
        snapshot: { project: { id: 'demo', name: 'Demo' }, inbox, tasks, counts: { running: 1, blocked: 87, pending: 0, done: 0 } },
      }],
    });
    return route.fulfill({
      status: 200,
      headers: { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' },
      body: `event: base\ndata: ${payload}\n\n`,
    });
  });
}

test('sidebar navigation opens screens, hands focus across phone drawer, persists drag width and restores Back', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const streams: string[] = [];
  page.on('request', request => { if (new URL(request.url()).pathname === '/events') streams.push(request.url()); });
  const connected = page.waitForResponse(response => new URL(response.url()).pathname === '/events');
  await page.goto('/tasks?view=goals');
  expect((await connected).ok()).toBe(true);
  const navigation = page.getByRole('navigation', { name: '탐색' });
  const banner = page.getByRole('banner');
  const taskLink = () => navigation.getByRole('link', { name: /^Task(?: ·|$)/ });
  const inboxLink = () => navigation.getByRole('link', { name: /^받은편지함(?: \d+)?$/ });
  const brandLink = () => navigation.getByRole('link', { name: /^Theora(?: ·|$)/ });

  await taskLink().focus();
  await page.setViewportSize({ width: 390, height: 844 });
  const mobileToggle = page.getByRole('button', { name: '탐색 열기', exact: true });
  await expect(mobileToggle).toBeFocused();
  await page.keyboard.press('Enter');
  const drawer = page.getByRole('dialog', { name: '탐색' });
  await expect(drawer).toBeVisible();
  await expect(drawer).toHaveAttribute('open', '');
  const drawerTask = drawer.getByRole('link', { name: /^Task(?: ·|$)/ });
  await drawerTask.focus();
  await expect(drawerTask).toBeFocused();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(drawer).toBeHidden();
  await expect(taskLink()).toBeFocused();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(mobileToggle).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(drawer).toBeVisible();
  await expect(drawer).toHaveAttribute('open', '');
  const drawerProject = drawer.getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
  await drawerProject.focus();
  await expect(drawerProject).toBeFocused();
  await page.setViewportSize({ width: 900, height: 844 });
  await expect(drawer).toBeHidden();
  await expect(navigation.getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ })).toBeFocused();
  await page.setViewportSize({ width: 1440, height: 900 });

  await expect(taskLink()).toHaveAttribute('aria-current', 'page');
  await inboxLink().click();
  await expect(page).toHaveURL(/\/inbox$/);
  await expect(inboxLink()).toHaveAttribute('aria-current', 'page');
  await navigation.getByRole('button', { name: /엔진|상태 확인 불가/ }).click();
  await page.getByRole('menu', { name: /^(?:엔진|상태 확인 불가)/ }).getByRole('menuitem', { name: '사용량 자세히', exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === '/usage');
  await expect(banner.getByRole('heading', { name: '사용량', exact: true })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/inbox$/);
  await expect(inboxLink()).toHaveAttribute('aria-current', 'page');
  await page.goBack();
  await expect(page).toHaveURL(/\/tasks\?view=goals$/);
  await expect(banner.getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
  await expect(taskLink()).toHaveAttribute('aria-current', 'page');
  await brandLink().click();
  await expect(page).toHaveURL(/\/$/);
  await page.goBack();
  await expect(page).toHaveURL(/\/tasks\?view=goals$/);
  expect(streams).toHaveLength(1);

  // Drag-resize the sidebar handle in real Chromium and verify the new width persists after reload.
  const beforeBox = await navigation.boundingBox();
  if (!beforeBox) throw new Error('Missing sidebar bounding box');
  const handle = page.getByTestId('astryx-sidenav-resize-handle');
  const handleBox = await handle.boundingBox();
  if (!handleBox) throw new Error('Missing sidebar resize handle');
  const startX = handleBox.x + handleBox.width / 2;
  const startY = handleBox.y + handleBox.height / 2;
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX + 80, startY, { steps: 6 });
  await page.mouse.up();
  await expect.poll(async () => (await navigation.boundingBox())?.width ?? 0).toBeGreaterThan(beforeBox.width + 30);
  const resizedBox = await navigation.boundingBox();
  if (!resizedBox) throw new Error('Missing resized sidebar bounding box');
  expect(resizedBox.width).toBeGreaterThanOrEqual(232);
  expect(resizedBox.width).toBeLessThanOrEqual(440);

  await page.reload();
  await expect(navigation).toBeVisible();
  const reloadedBox = await navigation.boundingBox();
  if (!reloadedBox) throw new Error('Missing reloaded sidebar bounding box');
  expect(Math.abs(reloadedBox.width - resizedBox.width)).toBeLessThanOrEqual(2);
});

test('clipped Task title shows one tooltip on hover and keyboard focus, skips unclipped and titled cells', async ({ page }) => {
  await page.setViewportSize({ width: 800, height: 800 });
  await page.clock.install({ time: new Date('2026-11-26T00:00:00Z') });
  await page.goto('/tasks');
  const table = page.getByRole('grid', { name: 'Task 보드', exact: true });
  const taskLink = table.locator('.board-task a').first();
  await expect(taskLink).toBeVisible();
  const fullTitle = await taskLink.innerText();
  expect(await taskLink.evaluate(node => node.scrollWidth > node.clientWidth + 1)).toBe(true);

  await page.clock.pauseAt(new Date('2026-11-26T01:00:00Z'));
  await taskLink.hover();
  await expect(page.getByRole('tooltip')).toHaveCount(0);
  await page.clock.runFor(400);
  await expect(page.getByRole('tooltip')).toHaveCount(1);
  await expect(page.getByRole('tooltip')).toHaveText(fullTitle);

  await page.getByRole('banner').hover();
  await expect(page.getByRole('tooltip')).toHaveCount(0);

  const titled = table.locator('.board-goal > span[title]').first();
  await expect(titled).toBeVisible();
  expect(await titled.evaluate(node => node.scrollWidth > node.clientWidth + 1)).toBe(true);
  await titled.hover();
  await page.clock.runFor(400);
  await expect(page.getByRole('tooltip')).toHaveCount(0);

  const taskRow = taskLink.locator('xpath=ancestor::tr[1]');
  await taskRow.focus();
  await expect(taskRow).toBeFocused();
  await taskLink.focus();
  await expect(taskLink).toBeFocused();
  await expect(page.getByRole('tooltip')).toHaveCount(1);
  await expect(page.getByRole('tooltip')).toHaveText(fullTitle);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('tooltip')).toHaveCount(0);

  await page.setViewportSize({ width: 1600, height: 900 });
  await expect.poll(() => taskLink.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true);
  await taskLink.hover();
  await page.clock.runFor(400);
  await expect(page.getByRole('tooltip')).toHaveCount(0);
});

test.describe('touch table title cells', () => {
  test.use({ hasTouch: true });
  test('non-link title cells stay on one line within the 48px row budget on 390px touch', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const situation = '터치 표에서 링크가 없는 긴 상황 설명이 여러 줄로 늘어나지 않고 한 줄 말줄임을 유지하는지 확인하는 문장입니다';
    await page.route('**/api/decisions*', route => {
      const project = new URL(route.request().url()).searchParams.get('project') ?? '';
      return route.fulfill({
        json: {
          project,
          rows: [{
            seq: '1', goal: 'g1', task: 't1', goal_title: 'Goal 1', task_title: 'Task 1',
            situation, choice: 'keep', verdict: 'ok', at: '2026-11-26T00:00:00Z',
          }],
          total: 1, page: 1, goal_options: ['g1'],
        },
      });
    });
    await page.goto('/decisions');
    const cell = page.locator('td[data-kind="title"]').first();
    await expect(cell).toContainText(situation);
    const metrics = await cell.evaluate(node => {
      const rowHeight = node.closest('tr')!.getBoundingClientRect().height;
      const textWrap = node.querySelector<HTMLElement>('.table-cell-content')!;
      const box = textWrap.getBoundingClientRect();
      const range = document.createRange();
      range.selectNodeContents(textWrap);
      const visibleLines = new Set(
        [...range.getClientRects()]
          .filter(rect => rect.width > 0 && rect.height > 0 && rect.bottom <= box.bottom + 1)
          .map(rect => Math.round(rect.top)),
      ).size;
      return { rowHeight, visibleLines, clipped: textWrap.scrollWidth > textWrap.clientWidth + 1 };
    });
    expect(metrics.visibleLines).toBe(1);
    expect(metrics.clipped).toBe(true);
    expect(metrics.rowHeight).toBeLessThanOrEqual(48);
  });
});

test.describe('touch sidebar targets', () => {
  test.use({ hasTouch: true });
  test('touch sidebar keeps expanded brand and collapsed 48px counted rail items at >= 44x44 without overlap or clipping', async ({ page }) => {
    await mockCountedSidebar(page);
    await page.setViewportSize({ width: 900, height: 800 });
    await page.goto('/tasks');
    const nav = page.getByRole('navigation', { name: '탐색' });
    const brand = nav.getByRole('link', { name: /^Theora/ });
    await expect(brand).toBeVisible();
    const brandBox = await brand.boundingBox();
    expect(brandBox).not.toBeNull();
    expect(brandBox!.width).toBeGreaterThanOrEqual(44);
    expect(brandBox!.height).toBeGreaterThanOrEqual(44);

    await nav.getByRole('button', { name: '사이드바 접기' }).click();
    await expect(nav.locator('.shell-rail-count')).toHaveCount(2);
    const metrics = await nav.evaluate(side => {
      const navRect = side.getBoundingClientRect();
      const controls = [...side.querySelectorAll<HTMLElement>('button, a[href]')].map(el => {
        const rect = el.getBoundingClientRect();
        return {
          label: el.getAttribute('aria-label') ?? el.textContent?.trim() ?? '',
          width: rect.width,
          height: rect.height,
          top: rect.top,
          bottom: rect.bottom,
          insideNav: rect.left >= navRect.left - 0.5 && rect.right <= navRect.right + 0.5,
        };
      });
      const badges = [...side.querySelectorAll<HTMLElement>('.shell-rail-count')].map(badge => {
        const icon = badge.parentElement!.querySelector<SVGElement>('svg')!;
        const iconRect = icon.getBoundingClientRect();
        const badgeRect = badge.getBoundingClientRect();
        return {
          fontSize: Number.parseFloat(getComputedStyle(badge).fontSize),
          overlaps: !(iconRect.bottom <= badgeRect.top + 0.5 || badgeRect.bottom <= iconRect.top + 0.5
            || iconRect.right <= badgeRect.left + 0.5 || badgeRect.right <= iconRect.left + 0.5),
          toRightOfIcon: badgeRect.left >= iconRect.right - 0.5,
          aboveIconTop: badgeRect.top < iconRect.top && badgeRect.bottom <= iconRect.bottom,
          insideNav: badgeRect.left >= navRect.left - 0.5 && badgeRect.right <= navRect.right + 0.5,
        };
      });
      return { navWidth: navRect.width, controls, badges };
    });
    expect(metrics.navWidth).toBeLessThanOrEqual(48.5);
    expect(metrics.controls.length).toBeGreaterThanOrEqual(5);
    for (let i = 0; i < metrics.controls.length; i++) {
      const control = metrics.controls[i];
      expect(control.width, control.label).toBeGreaterThanOrEqual(44);
      expect(control.height, control.label).toBeGreaterThanOrEqual(44);
      expect(control.insideNav, control.label).toBe(true);
      if (i > 0) expect(metrics.controls[i - 1].bottom, control.label).toBeLessThanOrEqual(control.top + 0.5);
    }
    for (const badge of metrics.badges) {
      expect(badge.fontSize).toBeGreaterThanOrEqual(11);
      expect(badge.overlaps).toBe(false);
      expect(badge.toRightOfIcon).toBe(true);
      expect(badge.aboveIconTop).toBe(true);
      expect(badge.insideNav).toBe(true);
    }
  });
});

test('phone drawer opens GoalImport above top layer, applies sidebar theme parts, and keeps two-digit collapsed badge at top-right >= 11px without clipping', async ({ page }) => {
  await mockCountedSidebar(page);

  // 1. Desktop sidebar applies custom --p-side-* part colors and Astryx selected styling on SideNavItem.
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  const nav = page.getByRole('navigation', { name: '탐색' });
  await expect(nav).toHaveClass(/astryx-side-nav/);
  const activeTask = nav.locator('a.astryx-side-nav-item[aria-current="page"]');
  await expect(activeTask).toBeVisible();
  await page.evaluate(() => {
    const root = document.documentElement.style;
    root.setProperty('--p-side-bg', 'rgb(18, 52, 86)');
    root.setProperty('--p-side-line', 'rgb(10, 20, 30)');
  });
  const themeStyles = await nav.evaluate(side => {
    const sideStyle = getComputedStyle(side);
    const itemStyle = getComputedStyle(side.querySelector('a.astryx-side-nav-item[aria-current="page"]')!);
    return {
      sideBg: sideStyle.backgroundColor,
      sideBorderWidth: sideStyle.borderRightWidth,
      sideBorderColor: sideStyle.borderRightColor,
      itemBg: itemStyle.backgroundColor,
      itemWeight: itemStyle.fontWeight,
      itemShadow: itemStyle.boxShadow,
    };
  });
  expect(themeStyles.sideBg).toBe('rgb(18, 52, 86)');
  expect(themeStyles.sideBorderWidth).toBe('1px');
  expect(themeStyles.sideBorderColor).toBe('rgb(10, 20, 30)');
  expect(themeStyles.itemBg).not.toBe('rgba(0, 0, 0, 0)');
  expect(Number(themeStyles.itemWeight)).toBeGreaterThanOrEqual(500);
  expect(themeStyles.itemShadow).toBe('none');

  // 2. Collapsed 48px rail renders two-digit count badges (12, 99) at top-right outside the icon at >= 11px without overlapping or clipping.
  await nav.getByRole('button', { name: '사이드바 접기' }).click();
  const badges = nav.locator('.shell-rail-count');
  await expect(badges).toHaveCount(2);
  await expect(badges.nth(0)).toHaveText('12');
  await expect(badges.nth(1)).toHaveText('99');
  const railMetrics = await nav.evaluate(side => {
    const navRect = side.getBoundingClientRect();
    return [...side.querySelectorAll<HTMLElement>('.shell-rail-count')].map(badge => {
      const icon = badge.parentElement!.querySelector<SVGElement>('svg')!;
      const iconRect = icon.getBoundingClientRect();
      const badgeRect = badge.getBoundingClientRect();
      const iconCenterY = (iconRect.top + iconRect.bottom) / 2;
      const badgeCenterY = (badgeRect.top + badgeRect.bottom) / 2;
      return {
        fontSize: Number.parseFloat(getComputedStyle(badge).fontSize),
        overlaps: !(iconRect.bottom <= badgeRect.top + 0.5 || badgeRect.bottom <= iconRect.top + 0.5
          || iconRect.right <= badgeRect.left + 0.5 || badgeRect.right <= iconRect.left + 0.5),
        toRightOfIcon: badgeRect.left >= iconRect.right - 0.5,
        aboveIconTop: badgeRect.top < iconRect.top && badgeCenterY < iconCenterY && badgeRect.bottom <= iconRect.bottom,
        insideNav: badgeRect.left >= navRect.left - 0.5 && badgeRect.right <= navRect.right + 0.5
          && badgeRect.top >= navRect.top - 0.5 && badgeRect.bottom <= navRect.bottom + 0.5,
      };
    });
  });
  for (const metric of railMetrics) {
    expect(metric.fontSize).toBeGreaterThanOrEqual(11);
    expect(metric.overlaps).toBe(false);
    expect(metric.toRightOfIcon).toBe(true);
    expect(metric.aboveIconTop).toBe(true);
    expect(metric.insideNav).toBe(true);
  }
  await assertSelectedWarnBadge(page, nav);

  // 3. Phone drawer opens GoalImport via Find command palette above an interactive non-inert page, accepts input, and restores focus on Escape.
  await page.setViewportSize({ width: 390, height: 844 });
  const toggle = page.getByRole('button', { name: '탐색 열기', exact: true });
  await toggle.click();
  const drawer = page.getByRole('dialog', { name: '탐색' });
  await expect(drawer).toBeVisible();
  await expect(drawer).toHaveAttribute('open', '');
  await expect(drawer.getByRole('button', { name: 'Goal 추가' })).toHaveCount(0);
  await drawer.getByRole('button', { name: '찾기', exact: true }).click();
  await expect(drawer).toBeHidden();
  const palette = page.getByRole('dialog', { name: '찾기' });
  await expect(palette).toBeVisible();
  await palette.getByRole('combobox', { name: '찾기' }).fill('Goal 추가');
  await palette.getByRole('option', { name: /Goal 추가/ }).click();
  const importDialog = page.getByRole('dialog', { name: 'Goal 추가' });
  await expect(importDialog).toBeVisible();
  const jsonInput = importDialog.getByLabel('Goal JSON');
  await jsonInput.click();
  await jsonInput.fill('{"title":"Phone import"}');
  await expect(jsonInput).toHaveValue('{"title":"Phone import"}');
  await page.keyboard.press('Escape');
  await expect(importDialog).toBeHidden();
  await expect(toggle).toBeFocused();
});
