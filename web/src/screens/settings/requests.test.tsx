import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { language, mountSettings } from './test-helpers';

beforeEach(language);
type Endpoint = '/judge/key' | '/judge/delete' | '/judge/enabled' | '/settings/retro' | '/retro/run';
const endpoints: Endpoint[] = ['/judge/key', '/judge/delete', '/judge/enabled', '/settings/retro', '/retro/run'];
async function ready(path: Endpoint) {
  const f = mountSettings(path.startsWith('/judge') ? '/settings/accounts' : '/settings/notify');
  await screen.findByRole('heading', { name: path.startsWith('/judge') ? '판정' : '자가개선' });
  if (path === '/judge/delete') {
    f.state.data.judge = { ...f.state.data.judge, google_key: true };
    act(() => f.store.tables({ project: 'A', tables: ['login'] }));
    await waitFor(() => expect(googleArea().getByRole('button', { name: '키 삭제' }).hasAttribute('disabled')).toBe(false));
  }
  f.calls.length = 0;
  return f;
}
function googleArea() { return within(screen.getByLabelText('Google API 키').closest('.settings-stack')!); }
async function perform(path: Endpoint) {
  const user = userEvent.setup();
  if (path === '/judge/key') {
    fireEvent.change(screen.getByLabelText('Google API 키'), { target: { value: 'test-key' } });
    await user.click(googleArea().getByRole('button', { name: '저장' }));
  } else if (path === '/judge/delete') {
    await user.click(googleArea().getByRole('button', { name: '키 삭제' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '삭제' }));
  } else if (path === '/judge/enabled') await user.click(screen.getByRole('button', { name: '판정 사용' }));
  else if (path === '/settings/retro') fireEvent.change(screen.getByLabelText('시각'), { target: { value: '04:15' } });
  else await user.click(screen.getByRole('button', { name: '지금 한 번 실행' }));
}
it.each(endpoints)('%s sends exactly one POST and one follow-up GET on success', async path => {
  const f = await ready(path);
  await perform(path);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1), { timeout: 2500 });
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
  expect(f.calls).toHaveLength(2);
});
it.each(endpoints.flatMap(path => [400, 409, 500].map(status => ({ path, status }))))('$path does not read settings after failed POST $status', async ({ path, status }) => {
  const f = await ready(path); f.state.status = status;
  await perform(path);
  await screen.findByText('save refused', {}, { timeout: 2500 });
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(0);
  expect(f.calls).toHaveLength(1);
});
it('defers a successful hidden key follow-up until visibility resynchronization', async () => {
  const f = await ready('/judge/key'), held = deferred<Response>();
  f.state.post = held.promise;
  await perform('/judge/key');
  act(() => f.store.setVisible(false));
  f.state.data.judge = { ...f.state.data.judge, google_key: true };
  await act(async () => held.resolve(Response.json({})));
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(0);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1));
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
});
it('reports retro acknowledgement separately and waits for settings observation before showing running', async () => {
  const f = await ready('/retro/run'), held = deferred<Response>();
  f.state.read = held.promise;
  await perform('/retro/run');
  await screen.findByText('실행 1개 중 접수 1');
  expect(screen.queryByText('실행 중')).toBeNull();
  await act(async () => held.resolve(Response.json({ ...f.state.data, retro: { ...f.state.data.retro, running: true } })));
  await screen.findByText('실행 중');
  expect(f.calls).toHaveLength(2);
});
