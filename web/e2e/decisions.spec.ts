import { expect, test } from './test';

const goal = 'G-1';
const taskPath = `/task/${goal}/T-1`;

test('opens the decisions list, marks Task active in sidebar, filters with real server reads, clears filters and reloads', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const initialRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && !new URL(response.url()).searchParams.has('task'));
  await page.goto('/decisions');
  expect((await initialRead).status()).toBe(200);
  await expect(page).toHaveURL(/\/decisions/);
  await expect(page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('link', { name: /^Task(?: ·|$)/ })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('banner').getByRole('heading', { name: 'Task', exact: true })).toBeVisible();
  await expect(page.locator('.header-list-bar').getByRole('navigation', { name: 'Task', exact: true }).getByRole('link', { name: '결정', exact: true })).toHaveAttribute('aria-current', 'true');
  const main = page.getByRole('main');
  await expect(main.getByText('정렬은 현재 페이지 안에만 적용됩니다.')).toBeVisible();
  await expect(main.getByText('결정 기록이 없습니다.')).toBeVisible();

  await page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ }).click();
  const projectMenu = page.getByRole('menu', { name: 'Theora', exact: true });
  await expect(projectMenu).toBeVisible();
  await expect(projectMenu.getByRole('menuitem').first()).toBeVisible();
  await expect(projectMenu.getByRole('menuitem', { name: '전체 프로젝트', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');

  const filteredRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && new URL(response.url()).searchParams.get('verdict') === 'ok');
  await main.getByRole('button', { name: /결정 판정 필터$/ }).click();
  await page.getByRole('option', { name: '통과', exact: true }).click();
  expect((await filteredRead).status()).toBe(200);
  await expect(main.getByText('일치하는 결정이 없습니다.')).toBeVisible();

  const clearedRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && !new URL(response.url()).searchParams.has('verdict'));
  const clearButton = main.getByRole('button', { name: '필터 지우기', exact: true });
  await expect(clearButton).toHaveCount(1);
  await clearButton.click();
  expect((await clearedRead).status()).toBe(200);
  await expect(main.getByText('결정 기록이 없습니다.')).toBeVisible();
  await expect(clearButton).toHaveCount(0);

  const reloadRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions');
  await main.getByRole('button', { name: '결정 다시 읽기', exact: true }).click();
  expect((await reloadRead).status()).toBe(200);
  await expect(main.getByText(/마지막 확인/)).toBeVisible();
});

test('loads and reloads the Task detail decision tab beside the decisions list and returns to /decisions on close', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${taskPath}?from=decisions`);
  const grid = page.getByRole('grid', { name: '결정', exact: true });
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(grid).toBeVisible();
  await expect(page.locator('.header-list-bar').getByRole('navigation', { name: 'Task', exact: true }).getByRole('link', { name: '결정', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(detail.getByRole('tab', { name: '결정', exact: true })).toBeVisible();

  const tabRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && new URL(response.url()).searchParams.get('goal') === goal
    && new URL(response.url()).searchParams.get('task') === 'T-1');
  await detail.getByRole('tab', { name: '결정', exact: true }).click();
  expect((await tabRead).status()).toBe(200);

  const panel = detail.getByRole('tabpanel', { name: '결정', exact: true });
  await expect(panel.getByText('결정 기록이 없습니다.')).toBeVisible();
  await expect(panel.getByText(/마지막 확인/)).toBeVisible();

  const reloadRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && new URL(response.url()).searchParams.get('task') === 'T-1');
  await panel.getByRole('button', { name: '결정 다시 읽기', exact: true }).click();
  expect((await reloadRead).status()).toBe(200);
  await expect(panel.getByText('결정 기록이 없습니다.')).toBeVisible();

  // Reloading keeps both the decisions list and Task detail; expanding covers the list and closing returns cleanly.
  await page.reload();
  await expect(page.getByRole('grid', { name: '결정', exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeVisible();
  await page.getByRole('region', { name: 'Task 상세', exact: true }).getByRole('button', { name: '확대', exact: true }).click();
  await expect(page.getByRole('grid', { name: '결정', exact: true })).toBeHidden();
  await page.getByRole('region', { name: 'Task 상세', exact: true }).getByRole('button', { name: '닫기', exact: true }).click();
  await expect(page).toHaveURL(/\/decisions/);
  await expect(page.getByRole('grid', { name: '결정', exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Task 상세', exact: true })).toBeHidden();
});
