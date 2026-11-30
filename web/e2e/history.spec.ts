import { expect, test } from './test';

test('history folds its view segments into one menu on a phone without losing the screen title', async ({ page }) => {
  for (const width of [375, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/done');
    const heading = page.getByRole('banner').getByRole('heading', { name: 'Task', exact: true });
    await expect(heading).toBeVisible();
    expect((await heading.boundingBox())!.width).toBeGreaterThan(0);
    // One trigger replaces the segment row that would otherwise overflow the phone header.
    await expect(page.getByRole('radiogroup', { name: '작업 이력 보기' })).toBeHidden();
    const trigger = page.getByRole('button', { name: '작업 이력 보기 · Goal별', exact: true });
    await trigger.click();
    await page.getByRole('menuitemradio', { name: 'Task별', exact: true }).click();
    await expect.poll(() => new URL(page.url()).searchParams.get('view')).toBe('tasks');
    await expect(page.getByRole('button', { name: '작업 이력 보기 · Task별', exact: true })).toBeFocused();
  }
});

test('opens completed history, expands a Goal and reads completion and merge metadata in both views', async ({ page }) => {
  const baseStream = page.waitForResponse(response => {
    const url = new URL(response.url());
    return url.pathname === '/events' && url.search === '';
  });
  await page.goto('/done');
  await expect(page.locator('.header-list-bar').getByRole('navigation', { name: 'Task', exact: true }).getByRole('link', { name: '이력', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(page.getByRole('main').getByRole('heading', { name: '작업 이력', exact: true })).toBeVisible();
  await expect(page.getByText('1–1 / 1 Goal')).toBeVisible();
  // Wait for the initial SSE base snapshot to commit before switching views so a late base revalidation does not shift the table during hover.
  expect((await baseStream).status()).toBe(200);
  await expect(page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('button', { name: /엔진 꺼짐/ })).toBeVisible();
  const goal = page.getByRole('row', { name: /실행 중과 대기와 실패가 섞인 보드 화면 판정 fixture/ });
  await expect(goal.getByText('1/5')).toBeVisible();
  await expect(page.locator('tr[data-task]')).toHaveCount(0);
  const toggle = goal.getByRole('button');
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  const task = page.getByRole('row', { name: /병합을 마친 행이 완료 상태로 보이는지 확인하는 두 번째 Task 제목/ });
  await expect(task.getByText('cccccccccccc')).toBeVisible();
  await expect(task.locator('time')).toBeVisible();
  const tasksRead = page.waitForResponse(response => {
    const url = new URL(response.url());
    return url.pathname === '/api/project-done' && url.searchParams.get('view') === 'tasks';
  });
  await page.getByRole('radiogroup', { name: '작업 이력 보기' }).getByText('Task별').click();
  expect((await tasksRead).status()).toBe(200);
  await expect(page.getByText('1–1 / 1 Task')).toBeVisible();
  await expect(task.getByRole('link')).toHaveAttribute('href', /^\/goal\/G-1\?project=/);
  await expect(page.getByRole('main').getByRole('status', { name: '불러오는 중…', exact: true })).toHaveCount(0);
  // Wait for SizedTable to finish measuring the remounted Task view so the completed column does not shift out from under the hover cursor.
  const scroll = page.getByRole('region', { name: '작업 이력 표 가로 스크롤', exact: true });
  await expect.poll(() => scroll.evaluate(el => {
    const table = el.querySelector('table');
    return table ? table.getBoundingClientRect().width >= el.clientWidth - 1 : false;
  })).toBe(true);
  const time = task.locator('time').locator('..').locator('..');
  await time.hover();
  await expect(page.getByRole('tooltip')).toBeVisible();
  await time.click();
  await expect(time).toHaveAttribute('aria-expanded', 'true');
  await expect(page).toHaveURL(/\/done\?view=tasks/);
  const filter = page.getByRole('button', { name: 'Goal 필터', exact: true });
  await filter.click();
  await expect(page.getByRole('combobox', { name: 'Goal 필터 값 찾기' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: 'Goal 필터 · 1개 선택', exact: true })).toBeFocused();
});

test('opens Task detail beside the history list, toggles close on re-click, and preserves list across reload and history navigation', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/done?view=tasks');
  const grid = page.getByRole('grid', { name: '작업 이력', exact: true });
  const taskRow = grid.getByRole('row', { name: /병합을 마친 행이 완료 상태로 보이는지 확인하는 두 번째 Task 제목/ });
  await expect(taskRow).toBeVisible();

  await taskRow.click();
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(detail).toBeVisible();
  await expect(grid).toBeVisible();
  await expect(taskRow).toHaveAttribute('aria-selected', 'true');
  await expect.poll(() => new URL(page.url()).searchParams.get('from')).toBe('done');
  await expect(page.locator('.header-list-bar').getByRole('navigation', { name: 'Task', exact: true }).getByRole('link', { name: '이력', exact: true })).toHaveAttribute('aria-current', 'true');

  // Reloading direct from=done detail keeps both the history list and Task detail.
  await page.reload();
  await expect(page.getByRole('grid', { name: '작업 이력', exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();

  // Re-clicking the selected row closes detail and keeps focus on the row.
  const reloadedRow = page.getByRole('grid', { name: '작업 이력', exact: true })
    .getByRole('row', { name: /병합을 마친 행이 완료 상태로 보이는지 확인하는 두 번째 Task 제목/ });
  await reloadedRow.click();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
  await expect(page).toHaveURL(/\/done\?.*view=tasks/);
  await expect.poll(() => reloadedRow.evaluate(node => node.contains(document.activeElement))).toBe(true);

  // Browser Back reopens detail beside the list; closing from detail returns focus to the row.
  await page.goBack();
  const reopened = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(reopened).toBeVisible();
  await expect(page.getByRole('grid', { name: '작업 이력', exact: true })).toBeVisible();
  await reopened.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(reopened).toBeHidden();
  await expect(reloadedRow).toBeFocused();
  await page.goBack();
  await expect(reopened).toBeVisible();
  await page.goForward();
  await expect(reopened).toBeHidden();
});
