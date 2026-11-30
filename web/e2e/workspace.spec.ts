import { expect, test } from './test';
import type { Locator, Page } from '@playwright/test';

const boardTitle = '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture';
const firstTask = '보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목';
const secondTask = 'gate 실패로 막힌 행이 실패 사유와 함께 보이는 세 번째 Task 제목';

async function mockMultiProjectWorkspace(page: Page) {
  const projects = [
    { id: 'A', name: 'Alpha', prefix: 'AL' },
    { id: 'B', name: 'Beta', prefix: 'BT' },
    { id: 'C', name: 'Gamma', prefix: 'GM' },
  ];
  await page.route('**/api/projects*', route => route.fulfill({ json: { projects } }));
  await page.route('**/api/design*', route => route.fulfill({ json: { projects, chats: [] } }));
  await page.route('**/api/project-board*', route => route.fulfill({ json: { goals: [] } }));
  await page.route('**/api/project-done*', route => route.fulfill({ json: { groups: [], page: 1, total: 0, projects } }));
  await page.route('**/api/goal/*', route => route.fulfill({
    json: { id: 'G-1', seq: 1, title: 'Alpha 첫 Goal', status: 'running', project: 'A', design: '', spec: '', tasks: [] },
  }));
  await page.route('**/events*', route => {
    const payload = JSON.stringify({
      sources: [
        {
          project: 'A', current: true, after: 1,
          snapshot: {
            project: projects[0],
            goals: [
              { id: 'G-1', seq: 1, title: 'Alpha 첫 Goal', status: 'running', done: 0, total: 2 },
              { id: 'G-2', seq: 2, title: 'Alpha 둘째 Goal', status: 'running', done: 0, total: 2 },
            ],
            tasks: [],
            finished: { rev: 'rev-a', goals: 0 },
          },
        },
        {
          project: 'B', after: 1,
          snapshot: {
            project: projects[1],
            goals: [{ id: 'G-10', seq: 10, title: 'Beta 첫 Goal', status: 'running', done: 0, total: 1 }],
            tasks: [],
            finished: { rev: 'rev-b', goals: 0 },
          },
        },
        {
          project: 'C', after: 1,
          snapshot: {
            project: projects[2],
            goals: [],
            tasks: [],
            finished: { rev: 'rev-c', goals: 0 },
          },
        },
      ],
    });
    return route.fulfill({
      status: 200,
      headers: { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' },
      body: `event: base\ndata: ${payload}\n\n`,
    });
  });
}

async function projectRowOrder(list: Locator): Promise<string[]> {
  return list.locator('[data-project-row]').evaluateAll(nodes =>
    nodes.map(node => (node as HTMLElement).dataset.projectRow ?? ''),
  );
}

async function mouseDragBetween(page: Page, from: Locator, to: Locator) {
  const fromBox = await from.boundingBox();
  const toBox = await to.boundingBox();
  if (!fromBox || !toBox) throw new Error('Missing drag target bounding box');
  await page.mouse.move(fromBox.x + fromBox.width / 2, fromBox.y + fromBox.height / 2);
  await page.mouse.down();
  await page.mouse.move(toBox.x + toBox.width / 2, toBox.y + toBox.height / 2, { steps: 12 });
  await page.mouse.up();
}

async function touchDragBetween(page: Page, from: Locator, to: Locator) {
  const fromBox = await from.boundingBox();
  const toBox = await to.boundingBox();
  if (!fromBox || !toBox) throw new Error('Missing touch drag target bounding box');
  const startX = Math.round(fromBox.x + fromBox.width / 2);
  const startY = Math.round(fromBox.y + fromBox.height / 2);
  const endX = Math.round(toBox.x + toBox.width / 2);
  const endY = Math.round(toBox.y + toBox.height / 2);
  const client = await page.context().newCDPSession(page);
  try {
    await client.send('Input.dispatchTouchEvent', {
      type: 'touchStart',
      touchPoints: [{ x: startX, y: startY, id: 1 }],
    });
    const steps = 10;
    for (let step = 1; step <= steps; step++) {
      const x = Math.round(startX + (endX - startX) * (step / steps));
      const y = Math.round(startY + (endY - startY) * (step / steps));
      await client.send('Input.dispatchTouchEvent', {
        type: 'touchMove',
        touchPoints: [{ x, y, id: 1 }],
      });
    }
    await client.send('Input.dispatchTouchEvent', {
      type: 'touchEnd',
      touchPoints: [],
    });
  } finally {
    await client.detach();
  }
}

test('workspace uses three live panes, a single Task expansion and an accessible Goal menu', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  let releaseGoal!: () => void;
  const goalReply = new Promise<void>(resolve => { releaseGoal = resolve; });
  await page.route('**/api/goal/G-1*', async route => { await goalReply; await route.continue(); });
  await page.goto('/goal/G-1');
  const nav = page.getByRole('navigation', { name: '탐색', exact: true });
  const sidebarList = nav.getByRole('region', { name: 'Goal 목록', exact: true });
  await expect(sidebarList).toBeVisible();
  await expect(page.getByRole('main', { name: 'Goal 작업 공간', exact: true }).getByRole('region', { name: 'Goal 목록', exact: true })).toHaveCount(0);
  await expect(sidebarList.getByRole('button', { name: new RegExp(boardTitle) })).toHaveAttribute('aria-current', 'true');
  const progress = page.getByRole('region', { name: 'Goal 진행', exact: true });
  await expect(page.getByRole('banner').getByRole('heading', { name: boardTitle, exact: true })).toBeVisible();
  await expect(progress).toBeVisible();
  await expect(page.getByRole('region', { name: 'Goal 대화', exact: true })).toBeVisible();
  await expect(page.getByRole('tablist', { name: 'Goal 작업 공간' })).toBeHidden();
  await expect(progress).toHaveAttribute('aria-busy', 'true');
  const first = progress.getByRole('button', { name: firstTask, exact: true });
  const box = await first.boundingBox();
  if (!box) throw new Error('Missing Task hit target');
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2); await page.mouse.down();
  releaseGoal(); await expect(progress).toHaveAttribute('aria-busy', 'false');
  await page.mouse.up();
  await expect(progress.getByRole('region', { name: '최근 로그' })).toBeVisible();
  await expect(progress.getByRole('list', { name: 'Task 단계' })).toBeVisible();
  await progress.getByRole('button', { name: secondTask, exact: true }).click();
  await expect(progress.getByRole('button', { name: firstTask, exact: true })).toHaveAttribute('aria-expanded', 'false');
  await expect(progress.getByRole('button', { name: secondTask, exact: true })).toHaveAttribute('aria-expanded', 'true');
  const trigger = page.getByRole('button', { name: 'Goal 메뉴', exact: true });
  await trigger.focus(); await page.keyboard.press('Enter');
  await page.getByRole('menuitem', { name: 'Goal 카드 보기' }).click();
  await expect(page.getByRole('dialog', { name: 'Goal 카드 보기' })).toContainText('G-1');
  await page.keyboard.press('Escape');
  await expect(trigger).toBeFocused();
  await page.setViewportSize({ width: 1000, height: 768 });
  await expect(page.getByRole('tab', { name: '진행', exact: true })).toBeVisible();
  await page.getByRole('tab', { name: '대화', exact: true }).click();
  await expect(progress).toBeHidden();
  await page.getByRole('tab', { name: '진행', exact: true }).click();
  await expect(progress.getByRole('button', { name: secondTask, exact: true })).toHaveAttribute('aria-expanded', 'true');
});

test('phone root opens the list, enters a Goal by keyboard and returns to its opener through Back and tabs', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  const list = page.getByRole('region', { name: 'Goal 목록', exact: true });
  const opener = list.getByRole('button', { name: new RegExp(boardTitle) });
  await expect(opener).toBeVisible(); await opener.focus(); await page.keyboard.press('Enter');
  await expect(list).toBeHidden();
  await expect(page.getByRole('region', { name: '진행', exact: true })).toBeFocused();
  await expect(page.getByRole('button', { name: '탐색 열기', exact: true })).toBeVisible();
  await expect(page.locator('.shell-bottom-nav')).toHaveCount(0);
  await page.getByRole('button', { name: firstTask, exact: true }).click();
  await expect(page.getByRole('region', { name: '최근 로그', exact: true })).toBeVisible();
  await page.setViewportSize({ width: 390, height: 470 });
  const panel = page.getByRole('tabpanel', { name: '진행', exact: true });
  const scroll = panel.locator('.workspace-detail-progress');
  await expect(scroll).toBeVisible();
  await expect.poll(() => scroll.evaluate(node => node.scrollHeight - node.clientHeight)).toBeGreaterThan(0);
  const before = await scroll.evaluate(node => node.scrollTop);
  await scroll.hover({ position: { x: 4, y: 4 } });
  const settled = await scroll.evaluateHandle(node => ({
    top: new Promise<number>(resolve => {
      node.addEventListener('scrollend', () => resolve(node.scrollTop), { once: true });
    }),
  }));
  await page.mouse.wheel(0, 200);
  const top = await settled.evaluate(state => state.top);
  await settled.dispose();
  expect(top).toBeGreaterThan(before);
  await page.getByRole('tab', { name: '대화', exact: true }).click();
  await expect(page.getByRole('tabpanel', { name: '대화', exact: true })).toBeVisible();
  await page.keyboard.press('ArrowLeft');
  await expect(page.getByRole('tab', { name: '진행', exact: true })).toHaveAttribute('aria-selected', 'true');
  await expect(panel).toBeVisible(); await expect(scroll).toBeVisible();
  expect(await scroll.evaluate(node => node.scrollTop)).toBe(top);
  await page.getByRole('button', { name: '뒤로', exact: true }).click();
  await expect(list).toBeVisible(); await expect(opener).toBeFocused();
});

test.describe('group table header budget on touch phone', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 375, height: 812 } });

  test('keeps GroupTable header single-line within 52px and folds search into an accessible popover', async ({ page }) => {
    await page.goto('/?group=active');
    expect(await page.evaluate(() => matchMedia('(hover: none), (pointer: coarse)').matches)).toBe(true);

    const groupView = page.getByRole('region', { name: '진행 중', exact: true });
    const head = groupView.locator('.workspace-group-head');
    await expect(head).toBeVisible();
    await expect(groupView.getByRole('searchbox', { name: '번호·제목 찾기' })).toHaveCount(0);

    const trigger = groupView.getByRole('button', { name: '번호·제목 찾기', exact: true });
    await expect(trigger).toBeVisible();
    const metrics = await head.evaluate(node => {
      const style = getComputedStyle(node);
      const headRect = node.getBoundingClientRect();
      const titleRect = node.querySelector('h1')!.getBoundingClientRect();
      const btnRect = node.querySelector('button')!.getBoundingClientRect();
      return {
        flexWrap: style.flexWrap,
        headHeight: headRect.height,
        titleTop: titleRect.top,
        titleBottom: titleRect.bottom,
        btnWidth: btnRect.width,
        btnHeight: btnRect.height,
        btnTop: btnRect.top,
        btnBottom: btnRect.bottom,
      };
    });
    expect(metrics.flexWrap).toBe('nowrap');
    expect(metrics.headHeight).toBeLessThanOrEqual(52);
    expect(metrics.btnWidth).toBeGreaterThanOrEqual(44);
    expect(metrics.btnHeight).toBeGreaterThanOrEqual(44);
    expect(Math.max(metrics.titleTop, metrics.btnTop)).toBeLessThan(Math.min(metrics.titleBottom, metrics.btnBottom));

    await trigger.tap();
    const search = page.getByRole('searchbox', { name: '번호·제목 찾기', exact: true });
    await expect(search).toBeVisible();
    await expect(search).toBeFocused();
    const inputMetrics = await search.evaluate(node => ({
      height: node.getBoundingClientRect().height,
      fontSize: Number.parseFloat(getComputedStyle(node).fontSize),
    }));
    expect(inputMetrics.height).toBeGreaterThanOrEqual(44);
    expect(inputMetrics.fontSize).toBeGreaterThanOrEqual(16);

    await search.fill('G-1');
    await expect(groupView.getByRole('grid', { name: '진행 중' }).getByText(boardTitle)).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(search).toHaveCount(0);
    await expect(trigger).toBeFocused();
    await expect(trigger).toHaveAttribute('data-filtered', 'true');
    await expect(groupView.getByRole('grid', { name: '진행 중' }).getByText(boardTitle)).toBeVisible();
  });
});

test('keeps desktop GroupTable header single-line without a stacked label and folds search when space is narrow', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/?group=active');
  const groupView = page.getByRole('region', { name: '진행 중', exact: true });
  const head = groupView.locator('.workspace-group-head');
  const search = groupView.getByRole('searchbox', { name: '번호·제목 찾기', exact: true });
  await expect(search).toBeVisible();

  const metrics = await head.evaluate(node => {
    const headRect = node.getBoundingClientRect();
    const titleRect = node.querySelector('h1')!.getBoundingClientRect();
    const inputRect = node.querySelector('input')!.getBoundingClientRect();
    const labelRect = node.querySelector('.control-label')!.getBoundingClientRect();
    return {
      flexWrap: getComputedStyle(node).flexWrap,
      headHeight: headRect.height,
      titleTop: titleRect.top,
      titleBottom: titleRect.bottom,
      inputTop: inputRect.top,
      inputBottom: inputRect.bottom,
      labelWidth: labelRect.width,
      labelHeight: labelRect.height,
    };
  });
  expect(metrics.flexWrap).toBe('nowrap');
  expect(metrics.headHeight).toBeLessThanOrEqual(52);
  expect(metrics.labelWidth).toBeLessThanOrEqual(1);
  expect(metrics.labelHeight).toBeLessThanOrEqual(1);
  expect(Math.max(metrics.titleTop, metrics.inputTop)).toBeLessThan(Math.min(metrics.titleBottom, metrics.inputBottom));

  // Narrowing desktop so stage width drops below the fold threshold folds search while preserving query and focus.
  await search.fill('G-1');
  await page.setViewportSize({ width: 800, height: 900 });
  const foldedSearch = page.getByRole('searchbox', { name: '번호·제목 찾기', exact: true });
  await expect(foldedSearch).toBeVisible();
  await expect(foldedSearch).toBeFocused();
  await expect(foldedSearch).toHaveValue('G-1');

  // Closing the popover returns focus to the folded search button; widening back on PC (800 -> 1000, non-phone)
  // hands focus from the removed button to the inline search input while preserving the query.
  await page.keyboard.press('Escape');
  const foldedTrigger = groupView.getByRole('button', { name: '번호·제목 찾기', exact: true });
  await expect(foldedTrigger).toBeFocused();
  await page.setViewportSize({ width: 1000, height: 900 });
  const expandedSearch = groupView.getByRole('searchbox', { name: '번호·제목 찾기', exact: true });
  await expect(expandedSearch).toBeVisible();
  await expect(expandedSearch).toBeFocused();
  await expect(expandedSearch).toHaveValue('G-1');
});

test('reorders project rows by fine-pointer drag and persists order across reload', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockMultiProjectWorkspace(page);
  await page.goto('/');

  const nav = page.getByRole('navigation', { name: '탐색', exact: true });
  const list = nav.getByRole('region', { name: 'Goal 목록', exact: true });
  await expect(list.locator('[data-project-row="A"]')).toBeVisible();
  await expect(list.getByRole('button', { name: '순서 이동', exact: true })).toHaveCount(0);
  expect(await projectRowOrder(list)).toEqual(['A', 'B', 'C']);

  const toggleA = list.locator('[data-project-row="A"] .workspace-project-toggle');
  const toggleB = list.locator('[data-project-row="B"] .workspace-project-toggle');
  await expect(toggleA).toHaveAttribute('aria-expanded', 'true');

  await mouseDragBetween(page, toggleA, toggleB);
  expect(await projectRowOrder(list)).toEqual(['B', 'A', 'C']);
  // Dragging must not accidentally collapse Project A.
  await expect(toggleA).toHaveAttribute('aria-expanded', 'true');

  // Reorder active Goals within Project A; cross-project drop onto Project B's Goal is ignored.
  const goalOrderA = () => list.locator('[data-reorder-box="goals:A"]').evaluateAll(nodes =>
    nodes.map(node => (node as HTMLElement).dataset.reorderItem ?? ''),
  );
  expect(await goalOrderA()).toEqual(['G-1', 'G-2']);
  const goalA1 = list.locator('[data-reorder-box="goals:A"][data-reorder-item="G-1"] .workspace-choice');
  const goalA2 = list.locator('[data-reorder-box="goals:A"][data-reorder-item="G-2"] .workspace-choice');
  const goalB1 = list.locator('[data-reorder-box="goals:B"][data-reorder-item="G-10"] .workspace-choice');
  await mouseDragBetween(page, goalA1, goalB1);
  expect(await goalOrderA()).toEqual(['G-1', 'G-2']);
  await mouseDragBetween(page, goalA1, goalA2);
  expect(await goalOrderA()).toEqual(['G-2', 'G-1']);

  await page.reload();
  await expect(list.locator('[data-project-row="A"]')).toBeVisible();
  expect(await projectRowOrder(list)).toEqual(['B', 'A', 'C']);
  expect(await goalOrderA()).toEqual(['G-2', 'G-1']);
});

test.describe('touch view-order handle', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

  test('ignores row-body drag and reorders only via the 44x44 reorder handle on touch', async ({ page }) => {
    await mockMultiProjectWorkspace(page);
    await page.goto('/');
    expect(await page.evaluate(() => matchMedia('(hover: none), (pointer: coarse)').matches)).toBe(true);

    const list = page.getByRole('region', { name: 'Goal 목록', exact: true });
    await expect(list.locator('[data-project-row="A"]')).toBeVisible();
    expect(await projectRowOrder(list)).toEqual(['A', 'B', 'C']);

    const rowA = list.locator('[data-project-row="A"]');
    const rowB = list.locator('[data-project-row="B"]');
    const handleA = rowA.locator('> [data-reorder-row] [data-reorder-handle]');
    const toggleA = rowA.locator('> [data-reorder-row] .workspace-project-toggle');
    const toggleB = rowB.locator('> [data-reorder-row] .workspace-project-toggle');
    await expect(handleA).toBeVisible();
    await expect(handleA).toHaveAccessibleName('순서 이동');

    const handleBox = await handleA.boundingBox();
    const toggleBox = await toggleA.boundingBox();
    if (!handleBox || !toggleBox) throw new Error('Missing touch handle or row button metrics');
    expect(handleBox.width).toBeGreaterThanOrEqual(44);
    expect(handleBox.height).toBeGreaterThanOrEqual(44);
    expect(handleBox.x + handleBox.width).toBeLessThanOrEqual(toggleBox.x + 1);

    // Dragging the row body with touch or mouse must not reorder on touch layout.
    await touchDragBetween(page, toggleA, toggleB);
    expect(await projectRowOrder(list)).toEqual(['A', 'B', 'C']);
    await mouseDragBetween(page, toggleA, toggleB);
    expect(await projectRowOrder(list)).toEqual(['A', 'B', 'C']);

    // Dragging from the 44x44 reorder handle reorders projects and persists across reload.
    await touchDragBetween(page, handleA, rowB);
    expect(await projectRowOrder(list)).toEqual(['B', 'A', 'C']);

    await page.reload();
    await expect(list.locator('[data-project-row="A"]')).toBeVisible();
    expect(await projectRowOrder(list)).toEqual(['B', 'A', 'C']);
  });
});

test('drags the progress/chat separator to resize the chat pane and persists width across reload', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/goal/G-1');

  const separator = page.getByRole('separator', { name: '대화 칸 폭 조절', exact: true });
  const chatRegion = page.getByRole('region', { name: '대화', exact: true });
  await expect(separator).toBeVisible();
  await expect(chatRegion).toBeVisible();

  const initialWidth = (await chatRegion.boundingBox())!.width;
  expect(initialWidth).toBeGreaterThanOrEqual(455);
  expect(initialWidth).toBeLessThanOrEqual(465);

  const sepBox = (await separator.boundingBox())!;
  const startX = sepBox.x + sepBox.width / 2;
  const startY = sepBox.y + sepBox.height / 2;
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX - 140, startY, { steps: 10 });
  await page.mouse.up();

  const widened = (await chatRegion.boundingBox())!.width;
  expect(widened).toBeGreaterThan(initialWidth + 100);
  expect(widened).toBeLessThanOrEqual(760);

  await page.reload();
  await expect(separator).toBeVisible();
  const reloadedWidth = (await chatRegion.boundingBox())!.width;
  expect(Math.abs(reloadedWidth - widened)).toBeLessThanOrEqual(2);

  // Shrink viewport to 1100px with a saved 760px preference: separator must clamp to available space and respond on the first step/drag.
  await page.evaluate(() => localStorage.setItem('workspace:chat-width', '760'));
  await page.setViewportSize({ width: 1100, height: 900 });
  await page.reload();
  await expect(separator).toBeVisible();
  await expect.poll(async () => Number(await separator.getAttribute('aria-valuenow'))).toBeLessThan(760);
  const clampedAria = Number(await separator.getAttribute('aria-valuenow'));
  const clampedRect = (await chatRegion.boundingBox())!.width;
  expect(Math.abs(clampedAria - clampedRect)).toBeLessThanOrEqual(2);

  await separator.focus();
  await page.keyboard.press('ArrowRight');
  await expect(separator).toHaveAttribute('aria-valuenow', String(clampedAria - 20));
  const afterKeyRect = (await chatRegion.boundingBox())!.width;
  expect(Math.abs(afterKeyRect - (clampedRect - 20))).toBeLessThanOrEqual(2);

  const narrowSepBox = (await separator.boundingBox())!;
  const narrowStartX = narrowSepBox.x + narrowSepBox.width / 2;
  const narrowStartY = narrowSepBox.y + narrowSepBox.height / 2;
  await page.mouse.move(narrowStartX, narrowStartY);
  await page.mouse.down();
  await page.mouse.move(narrowStartX + 80, narrowStartY, { steps: 8 });
  await page.mouse.up();
  const afterDragRect = (await chatRegion.boundingBox())!.width;
  expect(Math.abs(afterDragRect - (afterKeyRect - 80))).toBeLessThanOrEqual(4);
});
