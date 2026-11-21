import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { fixture, language } from './test-helpers';
import { createRouter } from '../../app/route';
import { readAddress } from '../../app/address';
import graphRoute from '../graph/route';
import route from './route';
import workspaceRoute from '../workspace/route';

beforeEach(() => language());
it.each([
  ['/tasks?view=graph', 'graph'], ['/?view=graph', 'graph'], ['/tasks?view=status', 'board'],
  ['/tasks?view=goals', 'board'], ['/task/g/t?view=graph&from=tasks&source=A', 'workspace'],
])('registers %s without competing with the integrated graph screen', (path, name) => {
  expect(createRouter([route, graphRoute, workspaceRoute])(readAddress(new URL(path, 'http://localhost')))?.name).toBe(name);
});
async function resize(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
it('shares compact view and grouping actions with the wide tools, preserving an open menu and handing focus back after widening', async () => {
  const user = userEvent.setup(); fixture(undefined, { path: '/tasks', slots: { view: () => <p>Goal view</p> } });
  const table = await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '프로젝트로 묶기' })); await resize(390);
  const trigger = screen.getByRole('button', { name: '보드 보기 · 상태별' }); await user.click(trigger);
  const group = screen.getByRole('menuitemcheckbox', { name: '프로젝트로 묶기' });
  expect(group.getAttribute('aria-checked')).toBe('true'); await user.click(group);
  expect(group.getAttribute('aria-checked')).toBe('false'); expect(localStorage.getItem('boardProjectGroups')).toBe('off');
  const goal = screen.getByRole('menuitemradio', { name: 'Goal별' }); goal.focus();
  await resize(1440); expect(document.activeElement).toBe(goal);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('radio', { name: '상태별' })));
  expect(screen.getByRole('grid')).toBe(table);
  await resize(390); await user.click(trigger); await user.click(screen.getByRole('menuitemradio', { name: 'Goal별' }));
  expect(new URLSearchParams(location.search).get('view')).toBe('goals'); expect(localStorage.getItem('boardView')).toBe('goals');
  expect(screen.getByText('Goal view')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '보드 보기 · Goal별' }));
  await user.click(screen.getByRole('menuitemradio', { name: '상태별' }));
  expect(screen.getByRole('grid')).toBe(table);
});
