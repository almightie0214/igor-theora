import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Requests } from '../../../data/test-helpers';
import type { ReactNode } from 'react';
import { ConsoleDataProvider, ConsoleStore, ApiClient } from '../../../data';
import type { Fetch } from '../../../data';
import { language } from '../../settings/test-helpers';
import { ForwardChat } from './ForwardChat';

export function mountTurn(children: ReactNode, fetcher: Fetch) {
  language();
  const store = new ConsoleStore(new ApiClient(fetcher));
  const view = render(<ConsoleDataProvider store={store}>{children}</ConsoleDataProvider>);
  return { store, ...view, update: (next: ReactNode) => view.rerender(<ConsoleDataProvider store={store}>{next}</ConsoleDataProvider>) };
}

it('forwards only to other projects with one scoped request and navigates to the returned source', async () => {
  const requests = new Requests(), user = userEvent.setup();
  mountTurn(<ForwardChat project="A" chat={3} turn={9} projects={[{ id: 'A', name: 'Same' }, { id: 'B', name: 'Other' }]} />, requests.fetch);
  const trigger = screen.getByRole('button', { name: '다른 프로젝트로 보내기' }); trigger.focus(); await user.keyboard('{ArrowDown}');
  expect(screen.queryByRole('menuitem', { name: 'Same' })).toBeNull();
  await user.click(await screen.findByRole('menuitem', { name: 'Other' }));
  expect(requests.calls[0].path).toBe('/design/forward?project=A'); expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({ chat: 3, turn: 9, target: 'B' });
  await act(async () => requests.calls[0].reply({ chat: 20, project: 'B' }));
  expect(window.location.pathname).toBe('/design/20'); expect(new URLSearchParams(window.location.search).get('source')).toBe('B'); expect(requests.calls).toHaveLength(1);
});
it('keeps forwarding failures inline and shows the empty-target explanation', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const f = mountTurn(<ForwardChat project="A" chat={3} turn={9} projects={[{ id: 'B', name: 'Other' }]} />, requests.fetch);
  await user.click(screen.getByRole('button', { name: '다른 프로젝트로 보내기' })); await user.click(await screen.findByRole('menuitem', { name: 'Other' }));
  await act(async () => requests.calls[0].reply({ error: 'forward refused' }, 500)); await screen.findByRole('alert');
  f.update(<ForwardChat project="A" chat={3} turn={9} projects={[]} />);
  await user.click(screen.getByRole('button', { name: '다른 프로젝트로 보내기' }));
  expect(await screen.findByText('등록된 다른 프로젝트가 없습니다.')).toBeTruthy();
});
