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
  for (let i = 0; i < 3; i++) act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  f.state.data.judge = { ...f.state.data.judge, google_key: true };
  await act(async () => held.resolve(Response.json({})));
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(0);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1));
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
});
it.each(endpoints)('%s coalesces a pre-response signal with its one direct status read', async path => {
  const f = await ready(path), post = deferred<Response>(), read = deferred<Response>();
  f.state.post = post.promise; f.state.read = read.promise;
  await perform(path);
  await waitFor(() => expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1), { timeout: 2500 });
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(0);
  f.state.post = null;
  await act(async () => post.resolve(Response.json({})));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1));
  await act(async () => read.resolve(Response.json(f.state.data)));
  expect(f.calls).toHaveLength(2);
});
it.each(endpoints)('%s retains a late signal after its direct status read has completed', async path => {
  const f = await ready(path), read = deferred<Response>(); f.state.read = read.promise;
  await perform(path);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1), { timeout: 2500 });
  await act(async () => read.resolve(Response.json(f.state.data)));
  f.state.read = null;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
  expect(f.calls).toHaveLength(3); // Two direct requests, then one independent SSE read.
});
it.each(endpoints)('%s does not lose an independent signal deferred during a failed write', async path => {
  const f = await ready(path), post = deferred<Response>(); f.state.post = post.promise;
  await perform(path);
  await waitFor(() => expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1), { timeout: 2500 });
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(0);
  f.state.post = null;
  await act(async () => post.resolve(Response.json({ error: 'save refused' }, { status: 400 })));
  await screen.findByText('save refused');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1));
  expect(f.calls).toHaveLength(2);
});
it('observes an external key change after a successful write that emitted no signal', async () => {
  const f = await ready('/judge/delete'), read = deferred<Response>();
  f.state.read = read.promise;
  // The key already exists and this successful write emits no login signal.
  await perform('/judge/key');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1));
  await act(async () => read.resolve(Response.json(f.state.data)));
  expect(f.calls).toHaveLength(2);
  f.state.read = null;
  f.state.data.judge = { ...f.state.data.judge, google_key: false };
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await googleArea().findByText(/키 없음/);
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2);
  expect(f.calls).toHaveLength(3); // No guessed self-signal suppression.
});
it('merges signal bursts during a settings read into at most one subsequent read', async () => {
  const f = await ready('/judge/key'), first = deferred<Response>(), trailing = deferred<Response>();
  f.state.read = first.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls).toHaveLength(1));
  for (let i = 0; i < 6; i++) act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect(f.calls).toHaveLength(1);
  f.state.read = trailing.promise;
  await act(async () => first.resolve(Response.json(f.state.data)));
  await waitFor(() => expect(f.calls).toHaveLength(2));
  await act(async () => trailing.resolve(Response.json(f.state.data)));
  expect(f.calls).toHaveLength(2);
});
it.each(['/judge/settings', '/judge/cap'])('%s adds no direct follow-up read and keeps a delayed signal', async path => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  await screen.findByRole('heading', { name: '판정' });
  if (path === '/judge/settings') {
    await user.click(screen.getByRole('button', { name: /판정 방식/ }));
    await user.click(await screen.findByRole('option', { name: '로컬 서버' }));
    fireEvent.change(screen.getByRole('textbox', { name: '서버 주소' }), { target: { value: 'http://localhost:8000' } });
  }
  f.calls.length = 0;
  if (path === '/judge/cap') fireEvent.change(screen.getByRole('spinbutton', { name: '월 상한 (USD)' }), { target: { value: '4' } });
  else await user.click(within(document.getElementById('judge')!).getAllByRole('button', { name: '저장' })[0]);
  await waitFor(() => expect(f.calls).toHaveLength(1), { timeout: 2500 });
  expect(f.calls[0].path).toBe(path);
  await act(async () => {});
  expect(f.calls).toHaveLength(1);
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1));
  expect(f.calls).toHaveLength(2);
});

it.each(['cancel-judge', 'cancel-retrieval', 'recover-retro'].flatMap(entry => [1, 4].map(signals => ({ entry, signals }))))(
  '$entry with $signals signals during its GET restores fields and observes the newer snapshot', async ({ entry, signals }) => {
    const f = await ready('/judge/delete'), user = userEvent.setup();
    const key = screen.getByLabelText('Google API 키') as HTMLInputElement;
    fireEvent.change(key, { target: { value: 'keep-key' } });
    await user.click(screen.getByRole('button', { name: /판정 방식/ }));
    await user.click(await screen.findByRole('option', { name: '로컬 서버' }));
    const judge = within(document.getElementById('judge')!);
    const judgeModel = judge.getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
    fireEvent.change(judgeModel, { target: { value: 'keep-judge' } });
    await user.click(screen.getByRole('button', { name: /검색 방식/ }));
    await user.click(await screen.findByRole('option', { name: 'embedding' }));
    const retrieval = within(document.getElementById('retrieval')!);
    const retrievalModel = retrieval.getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
    fireEvent.change(retrievalModel, { target: { value: 'keep-retrieval' } });
    if (entry === 'recover-retro') {
      await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
      f.state.status = 409;
      fireEvent.change(screen.getByLabelText('시각'), { target: { value: '04:15' } });
      await within(document.getElementById('retro')!).findByText('save refused', {}, { timeout: 2500 });
      f.state.status = 200;
    }
    const old = structuredClone(f.state.data), first = deferred<Response>(), trailing = deferred<Response>();
    f.state.read = first.promise; f.calls.length = 0;
    if (entry === 'recover-retro') await user.click(within(document.getElementById('retro')!).getByRole('button', { name: '새로고침' }));
    else await user.click((entry === 'cancel-judge' ? judge : retrieval).getAllByRole('button', { name: '취소' })[0]);
    await waitFor(() => expect(f.calls).toHaveLength(1));
    f.state.data = { ...f.state.data, judge: { ...f.state.data.judge, google_key: false } };
    for (let i = 0; i < signals; i++) act(() => f.store.tables({ project: 'A', tables: ['login'] }));
    expect(f.calls).toHaveLength(1);
    f.state.read = trailing.promise;
    await act(async () => first.resolve(Response.json(old)));
    await waitFor(() => expect(f.calls).toHaveLength(2));
    if (entry === 'cancel-judge') expect(judge.queryByRole('textbox', { name: '모델 이름' })).toBeNull();
    else expect(judgeModel.value).toBe('keep-judge');
    if (entry === 'cancel-retrieval') expect(retrieval.queryByRole('textbox', { name: '모델 이름' })).toBeNull();
    else expect(retrievalModel.value).toBe('keep-retrieval');
    if (entry === 'recover-retro') expect((screen.getByLabelText('시각') as HTMLInputElement).value).toBe('03:00');
    await act(async () => trailing.resolve(Response.json(f.state.data)));
    await waitFor(() => expect(key.closest('.settings-stack')?.textContent).toContain('키 없음'));
    expect(key.value).toBe('keep-key');
    expect(f.calls.filter(call => call.path === '/api/settings' && call.method === 'GET')).toHaveLength(2);
    expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(0);
  },
);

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
