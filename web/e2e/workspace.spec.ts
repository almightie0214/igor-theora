import { expect, test } from './test';

const boardTitle = '실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture';
const firstTask = '보드에 실행 중 행과 상태 점 라벨을 함께 보여 주는 첫 번째 Task 제목';
const secondTask = 'gate 실패로 막힌 행이 실패 사유와 함께 보이는 세 번째 Task 제목';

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
