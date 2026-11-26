import { platform, release, cpus } from 'node:os';
import { writeFile } from 'node:fs/promises';
import { expect, test } from './test';

test('fixture board opens and closes detail, restores its row, and filters Goals with the input combobox', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 }); await page.goto('/tasks?view=status');
  const table = page.getByRole('grid', { name: 'Task 보드' });
  const row = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first();
  await expect(row).toBeVisible(); const title = await row.locator('.board-task a').innerText();
  await expect(page.getByRole('banner').getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
  await row.click();
  await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
  await expect(table).toBeVisible();
  await expect(row).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(table).toBeVisible(); await expect.poll(() => row.evaluate(node => node.contains(document.activeElement))).toBe(true);
  await row.focus(); await page.keyboard.press('Enter'); await expect(page.getByRole('heading', { name: title, exact: true })).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
  await row.click(); await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
  await page.getByRole('region', { name: 'Task 상세', exact: true }).getByRole('button', { name: '닫기', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
  await page.getByRole('button', { name: 'Goal 필터', exact: true }).click();
  const input = page.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await expect(input).toBeFocused(); await input.press('ArrowDown'); await input.press('Enter');
  await expect(input).toBeFocused(); await input.press('Escape');
  const selectedFilter = page.getByRole('button', { name: /Goal 필터.*1개 선택/ });
  await expect(selectedFilter).toBeFocused(); await expect(selectedFilter).toHaveAttribute('aria-pressed', 'true');
  await page.setViewportSize({ width: 390, height: 844 });
  await table.locator('.board-task a').first().click(); await expect(table).toBeHidden();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '뒤로', exact: true }).click(); await expect(table).toBeVisible();
});

test.describe('touch board', () => {
  test.use({ hasTouch: true });
  test('taps activate once and compact tools retain selection and focus through viewport changes', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.addInitScript(() => {
      const paths: string[] = [];
      window.addEventListener('theora:navigate', () => { paths.push(location.pathname); document.documentElement.dataset.boardNavigation = JSON.stringify(paths); });
    });
    await page.goto('/tasks?view=status');
    const table = page.getByRole('grid', { name: 'Task 보드' });
    const row = table.getByRole('row').filter({ has: page.locator('[data-board-key]') }).first(), body = row.locator('[data-column=stage]');
    await body.tap(); await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
    const path = new URL(page.url()).pathname;
    await expect(page.locator('html')).toHaveAttribute('data-board-navigation', JSON.stringify([path]));
    await page.getByRole('region', { name: 'Task 상세', exact: true }).getByRole('button', { name: '닫기', exact: true }).tap();
    await expect(table).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-board-navigation', JSON.stringify([path, '/tasks']));
    for (const width of [375, 390, 428]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(page.getByRole('banner').getByRole('heading', { name: 'Task 보드', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: '검색', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: /^엔진 상태/ })).toBeVisible();
      await page.getByRole('button', { name: '보드 보기 · 상태별', exact: true }).tap();
      await expect(page.getByRole('menuitemradio', { name: '상태별' })).toHaveAttribute('aria-checked', 'true');
      const group = page.getByRole('menuitemcheckbox', { name: '프로젝트로 묶기' });
      await group.tap(); await expect(group).toHaveAttribute('aria-checked', 'true'); await group.tap();
      await page.getByRole('menuitemradio', { name: '그래프' }).focus();
      await page.setViewportSize({ width: 1440, height: 900 });
      await expect(page.getByRole('menuitemradio', { name: '그래프' })).toBeFocused();
      await page.keyboard.press('Escape'); await expect(page.getByRole('radio', { name: '상태별' })).toBeFocused();
      await expect(table).toBeVisible();
    }
  });
  test('keeps heading and required controls reachable with longer translated labels on touch', async ({ page }) => {
    await page.route('**/static/lang.js', route => route.fulfill({ contentType: 'text/javascript', body: `
      export const langCode = 'en'; export const languages = [];
      const labels = {'Task 보드':'Task board','보드 보기':'Board view','상태별':'Tasks grouped by current status',
        'Goal별':'Tasks grouped by Goal','그래프':'Dependency graph','검색':'Search','엔진 꺼짐':'Engine off','받은편지함':'Inbox'};
      export const t = (id, ...args) => (labels[id] || id).replace(/\\{(\\d+)\\}/g, (_, n) => String(args[Number(n)]));
    ` }));
    await page.goto('/tasks?view=status');
    for (const width of [375, 390, 428]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(page.getByRole('banner').getByRole('heading', { name: 'Task board', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Search', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: /^엔진 상태/ })).toBeVisible();
      await expect(page.getByRole('button', { name: 'Inbox', exact: true })).toBeVisible();
      const trigger = page.getByRole('button', { name: 'Board view · Tasks grouped by current status' });
      await trigger.tap(); await expect(page.getByRole('menuitemradio', { name: 'Tasks grouped by current status' })).toBeVisible();
      await page.keyboard.press('Escape'); await expect(trigger).toBeFocused();
    }
  });
});

test('measures one native rows merge on a 200-Task board without detail while retaining the menu, focus and scroll', async ({ page, browser }, info) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const tasks = Array.from({ length: 200 }, (_, index) => ({ id: 'task-' + index, goal: 'measure', seq: index + 1,
    goal_seq: 1, goal_title: 'Measurement Goal', title: 'Task ' + index,
    status: index === 0 ? 'running' : index === 1 ? 'paused' : 'ready', execution: { active: index === 0 } }));
  const snapshot = { project: { id: 'measure', name: 'Measurement', prefix: 'ME' }, tasks, graph_tasks: [], goals: [],
    execution: { available: false, generation: 1 } };
  await page.route('**/api/projects', route => route.fulfill({ json: { projects: [{ id: 'measure', name: 'Measurement' }] } }));
  let releaseRows!: () => void, releaseFocusRows!: () => void;
  const ready = new Promise<void>(resolve => { releaseRows = resolve; });
  const focusReady = new Promise<void>(resolve => { releaseFocusRows = resolve; }); let connections = 0;
  await page.route('**/events*', async route => {
    const connection = ++connections;
    if (connection > 3) { await route.abort(); return; }
    if (connection === 2) await ready;
    if (connection === 3) await focusReady;
    const event = connection === 1 ? 'base' : 'rows';
    const update = connection === 2 ? { ...tasks[199], title: 'Measured update' } : { ...tasks[1], status: 'ready' };
    const body = connection === 1 ? { sources: [{ project: 'measure', current: true, after: 1, snapshot }] }
      : { source: 'measure', tasks: [update] };
    await route.fulfill({ contentType: 'text/event-stream', body: `retry: 50\nevent: ${event}\ndata: ${JSON.stringify(body)}\n\n` });
  });
  // Native transport/DOM stay intact; observe dispatch before production listeners.
  await page.addInitScript(() => {
    const Native = window.EventSource;
    window.EventSource = class extends Native {
      constructor(url: string | URL, options?: EventSourceInit) {
        super(url, options); this.addEventListener('rows', () => performance.mark('board-rows-start'));
      }
    };
  });
  await page.goto('/tasks?view=status'); await expect(page.locator('[data-board-key]')).toHaveCount(200);
  const row = page.getByRole('row').filter({ has: page.getByRole('link', { name: 'Task 0', exact: true }) });
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toHaveCount(0);
  const trigger = page.getByRole('button', { name: 'T-1 · 더 보기', exact: true });
  await trigger.click(); await page.getByRole('menuitem', { name: '상세', exact: true }).focus();
  await page.evaluate(() => {
    const box = document.querySelector<HTMLElement>('.board-content')!; box.scrollTop = 140;
    const rows = [...document.querySelectorAll('[data-board-key]')];
    const observer = new MutationObserver(() => {
      if (!box.textContent?.includes('Measured update')) return;
      observer.disconnect(); requestAnimationFrame(() => {
        performance.measure('board-rows-frame', 'board-rows-start');
        document.documentElement.dataset.boardNodesKept = String(rows.every(node => node.isConnected));
      });
    });
    observer.observe(box, { subtree: true, childList: true, characterData: true });
  });
  releaseRows(); await expect(page.locator('html')).toHaveAttribute('data-board-nodes-kept', 'true');
  await expect(page.getByRole('menuitem', { name: '상세', exact: true })).toBeFocused();
  await expect(row).toHaveAttribute('aria-selected', 'false');
  expect(await page.locator('.board-content').evaluate(node => node.scrollTop)).toBe(140);
  const duration = await page.evaluate(() => performance.getEntriesByName('board-rows-frame')[0].duration);
  const evidence = { tasks: 200, changed: 1, detailOpen: false, legacyComparison: false, durationMs: duration, viewport: '1440x900', browser: browser.version(),
    platform: platform(), release: release(), cpu: cpus()[0].model, boundary: 'native rows event dispatch to next animation frame after DOM update' };
  console.log('BOARD_ROWS_MEASUREMENT ' + JSON.stringify(evidence));
  const attachment = info.outputPath('board-rows-measurement.json');
  await writeFile(attachment, JSON.stringify(evidence, null, 2));
  await info.attach('board-rows-measurement', { path: attachment, contentType: 'application/json' });
  console.log('BOARD_ROWS_ATTACHMENT ' + attachment);
  expect(duration).toBeGreaterThan(0); await page.keyboard.press('Escape'); await expect(trigger).toBeFocused();
  const chip = page.locator('.table-group-actions').getByRole('button', { name: '실행 중 1', exact: true });
  await chip.click(); await chip.click(); await expect(chip).toBeFocused(); releaseFocusRows();
  await expect(chip).toHaveCount(0);
  const group = page.getByRole('button', { name: '실행 중 1', exact: true });
  await expect.poll(() => group.evaluate(node => node.closest('tr')?.contains(document.activeElement))).toBe(true);
});
