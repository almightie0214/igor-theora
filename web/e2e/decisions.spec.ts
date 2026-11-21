import { expect, test } from './test';

const goal = 'theora-uicheck-board';
const taskPath = `/task/${goal}/board-states`;

test('opens the decisions list from navigation, filters with real server reads, clears filters and reloads', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/tasks');
  const initialRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && !new URL(response.url()).searchParams.has('task'));
  await page.getByRole('navigation', { name: '탐색', exact: true }).getByRole('link', { name: '결정', exact: true }).click();
  expect((await initialRead).status()).toBe(200);
  await expect(page).toHaveURL(/\/decisions/);
  await expect(page.getByRole('banner').getByRole('heading', { name: '결정', exact: true })).toBeVisible();
  const main = page.getByRole('main');
  await expect(main.getByText('정렬은 현재 페이지 안에만 적용됩니다.')).toBeVisible();
  await expect(main.getByText('결정 기록이 없습니다.')).toBeVisible();

  await page.getByRole('button', { name: /프로젝트$/ }).click();
  await expect(page.getByRole('option', { name: '전체 프로젝트', exact: true })).toHaveCount(0);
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

test('loads and reloads the Task detail decision tab against the fixture server and returns to /decisions when opened from decisions', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${taskPath}?from=decisions`);
  const detail = page.getByRole('region', { name: 'Task 상세', exact: true });
  await expect(detail.getByRole('tab', { name: '결정', exact: true })).toBeVisible();

  const tabRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && new URL(response.url()).searchParams.get('goal') === goal
    && new URL(response.url()).searchParams.get('task') === 'board-states');
  await detail.getByRole('tab', { name: '결정', exact: true }).click();
  expect((await tabRead).status()).toBe(200);

  const panel = detail.getByRole('tabpanel', { name: '결정', exact: true });
  await expect(panel.getByText('결정 기록이 없습니다.')).toBeVisible();
  await expect(panel.getByText(/마지막 확인/)).toBeVisible();

  const reloadRead = page.waitForResponse(response => new URL(response.url()).pathname === '/api/decisions'
    && new URL(response.url()).searchParams.get('task') === 'board-states');
  await panel.getByRole('button', { name: '결정 다시 읽기', exact: true }).click();
  expect((await reloadRead).status()).toBe(200);
  await expect(panel.getByText('결정 기록이 없습니다.')).toBeVisible();

  await detail.getByRole('button', { name: '닫기', exact: true }).click();
  await expect(page).toHaveURL(/\/decisions/);
  await expect(page.getByRole('grid', { name: '결정', exact: true })).toBeVisible();
});
