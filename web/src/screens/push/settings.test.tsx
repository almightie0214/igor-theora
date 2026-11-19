import { Activity } from 'react';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { PushSettings } from './settings';
import { fixture } from './test-helpers';

const enable = () => screen.getByRole('button', { name: '이 기기에서 알림 받기' }) as HTMLButtonElement;
const disable = () => screen.getByRole('button', { name: '이 기기 알림 끄기' }) as HTMLButtonElement;
const testButton = () => screen.getByRole('button', { name: '테스트 알림' }) as HTMLButtonElement;
async function ready(f: ReturnType<typeof fixture>) {
  f.mount();
  await screen.findByText('이 기기 알림이 꺼져 있습니다.');
  return userEvent.setup();
}
async function confirmOff(user: ReturnType<typeof userEvent.setup>) {
  await user.click(disable());
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '이 기기 알림 끄기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
}

it('subscribes only on request, tests and confirms removal with cancel/Escape focus return', async () => {
  const f = fixture(), user = await ready(f);
  expect(f.state.permissions).toBe(0);
  expect(disable().disabled).toBe(true); expect(testButton().disabled).toBe(true);
  await user.click(enable());
  await screen.findByText('이 기기에서 알림을 받습니다.');
  expect(f.state.permissions).toBe(1); expect(f.state.saved).toEqual({ device: 'B' });
  expect(f.state.options?.userVisibleOnly).toBe(true);
  expect([...new Uint8Array(f.state.options!.applicationServerKey as Uint8Array)]).toEqual([251, 255]);
  expect(f.calls.at(-1)).toEqual({ path: '/settings/push/subscribe', body: { endpoint: 'https://push.invalid/test', p256dh: 'public', auth: 'auth' } });
  await user.click(testButton());
  await screen.findByText('테스트 알림을 전송 서비스에 보냈습니다.');
  expect(f.calls.at(-1)).toEqual({ path: '/settings/push/test', body: { device: 'B' } });
  const count = f.calls.length;
  for (const cancel of ['취소', 'Escape']) {
    await user.click(disable());
    if (cancel === 'Escape') await user.keyboard('{Escape}');
    else await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: cancel }));
    await waitFor(() => expect(document.activeElement).toBe(disable()));
    expect(f.calls).toHaveLength(count); expect(f.state.saved).toEqual({ device: 'B' });
  }
  await confirmOff(user);
  await screen.findByText('이 기기 알림이 꺼져 있습니다.');
  expect(f.calls.at(-1)).toEqual({ path: '/settings/push/unsubscribe', body: { device: 'B' } });
  expect(f.state.saved).toBeNull(); expect(f.state.subscribed).toBe(false);
});

it.each(['denied', 'default'] as const)('reports %s permission without subscribing', async grant => {
  const f = fixture(); f.state.grant = grant;
  const user = await ready(f); await user.click(enable());
  await screen.findByText(grant === 'denied' ? '알림 권한이 거부되었습니다. 기기 설정에서 허용하세요.' : '알림 권한을 허용하지 않았습니다.');
  expect(f.calls).toHaveLength(1); expect(f.state.subscriptions).toBe(0);
  expect(enable().disabled).toBe(grant === 'denied');
});

it.each([
  ['install', '홈 화면에 앱을 추가한 뒤 알림을 켜세요.'],
  ['unsupported', '이 기기는 알림을 지원하지 않습니다.'],
  ['address', '이 주소에서는 알림을 지원하지 않습니다.'],
] as const)('disables all actions for %s without requesting permission', async (kind, message) => {
  const f = fixture();
  if (kind === 'address') f.state.supported = false; else f.state.missing = kind;
  f.mount(); await screen.findByText(message);
  expect(enable().disabled).toBe(true); expect(disable().disabled).toBe(true); expect(testButton().disabled).toBe(true);
  expect(f.state.permissions).toBe(0); expect(f.state.registered).toBe(0);
  expect(f.calls).toHaveLength(kind === 'address' ? 1 : 0);
});

it.each(['read', 'api', 'worker'] as const)('reports %s preparation failure and recovers on re-entry', async failure => {
  const f = fixture(); f.state.storageReadFail = failure === 'read'; f.state.managerFail = failure === 'worker';
  if (failure === 'api') f.state.failedPath = '/api/push';
  const draw = (visible: boolean) => f.tree(<Activity mode={visible ? 'visible' : 'hidden'}><PushSettings /></Activity>);
  const view = render(draw(true));
  await screen.findByText('알림 상태를 확인하지 못했습니다. 다시 여세요.'); expect(enable().disabled).toBe(true);
  view.rerender(draw(false));
  f.state.storageReadFail = false; f.state.managerFail = false; f.state.failedPath = '';
  view.rerender(draw(true));
  await screen.findByText('이 기기 알림이 꺼져 있습니다.'); expect(enable().disabled).toBe(false);
});

it.each([false, true])('restores a saved device with browser subscription=%s', async subscribed => {
  const f = fixture(); f.state.saved = { device: 'device & query' }; f.state.serverActive = true; f.state.subscribed = subscribed;
  const draw = (visible: boolean) => f.tree(<Activity mode={visible ? 'visible' : 'hidden'}><PushSettings /></Activity>);
  const view = render(draw(true));
  await screen.findByText(subscribed ? '이 기기에서 알림을 받습니다.' : '이 기기 알림이 꺼져 있습니다.');
  expect(f.calls[0].path).toBe('/api/push?device=device%20%26%20query');
  expect(enable().disabled).toBe(subscribed); expect(testButton().disabled).toBe(!subscribed);
  expect(disable().disabled).toBe(false);
  view.rerender(draw(false)); f.state.saved = { device: 'C' }; f.state.serverActive = false;
  view.rerender(draw(true));
  await waitFor(() => expect(f.calls.at(-1)?.path).toBe('/api/push?device=C'));
  await screen.findByText('이 기기 알림이 꺼져 있습니다.'); expect(testButton().disabled).toBe(true);
});

it('keeps an already denied device removable without requesting permission', async () => {
  const f = fixture(); f.state.permission = 'denied'; f.state.saved = { device: 'B' }; f.state.subscribed = true; f.state.serverActive = true;
  f.mount(); await screen.findByText('알림 권한이 거부되었습니다. 기기 설정에서 허용하세요.');
  expect(enable().disabled).toBe(true);
  await confirmOff(userEvent.setup()); expect(f.state.saved).toBeNull(); expect(f.state.permissions).toBe(0);
});

it.each(['subscribe', 'browser', 'test', 'unsubscribe'] as const)('allows retry after %s failure', async failure => {
  const f = fixture(), user = await ready(f);
  if (failure === 'subscribe' || failure === 'browser') {
    f.state.failedPath = failure === 'subscribe' ? '/settings/push/subscribe' : ''; f.state.subscribeFail = failure === 'browser';
    await user.click(enable()); await screen.findByText('알림을 등록하지 못했습니다. 다시 시도하세요.');
    expect(f.state.saved).toBeNull();
    f.state.failedPath = ''; f.state.subscribeFail = false;
  }
  await user.click(enable()); await screen.findByText('이 기기에서 알림을 받습니다.');
  if (failure === 'subscribe') expect(f.state.subscriptions).toBe(1);
  if (failure === 'test') {
    f.state.failedPath = '/settings/push/test'; await user.click(testButton());
    await screen.findByText('테스트 알림을 보내지 못했습니다. 다시 시도하세요.');
    f.state.failedPath = ''; await user.click(testButton()); await screen.findByText('테스트 알림을 전송 서비스에 보냈습니다.');
  }
  if (failure === 'unsubscribe') {
    f.state.failedPath = '/settings/push/unsubscribe'; await confirmOff(user);
    await screen.findByText('알림을 끄지 못했습니다. 다시 시도하세요.');
    expect(f.state.saved).toEqual({ device: 'B' }); expect(f.state.subscribed).toBe(true); expect(testButton().disabled).toBe(false);
    f.state.failedPath = ''; await confirmOff(user); expect(f.state.saved).toBeNull();
  }
});

it.each([false, true])('compensates failed device persistence with failed rollback=%s', async rollbackFailed => {
  const f = fixture(); f.state.storageFail = true;
  if (rollbackFailed) f.state.failedPath = '/settings/push/unsubscribe';
  const user = await ready(f); await user.click(enable());
  await screen.findByText(rollbackFailed ? '기기 저장과 서버 해제에 실패했습니다. 이 기기 알림 끄기를 다시 시도하세요.' : '기기에 알림 정보를 저장하지 못해 서버 구독을 해제했습니다.');
  expect(f.calls.slice(1).map(call => call.path)).toEqual(['/settings/push/subscribe', '/settings/push/unsubscribe']);
  expect(testButton().disabled).toBe(true); expect(disable().disabled).toBe(false);
  f.state.storageFail = false; f.state.failedPath = '';
  await confirmOff(user);
  if (rollbackFailed) expect(f.calls.at(-1)).toEqual({ path: '/settings/push/unsubscribe', body: { device: 'B' } });
  expect(f.state.saved).toBeNull(); expect(f.state.subscribed).toBe(false);
});

it('retains an unpersisted device across hiding and reopening after both storage and compensation fail', async () => {
  const f = fixture(); f.state.storageFail = true; f.state.failedPath = '/settings/push/unsubscribe';
  const draw = (visible: boolean) => f.tree(<Activity mode={visible ? 'visible' : 'hidden'}><PushSettings /></Activity>);
  const view = render(draw(true)), user = userEvent.setup();
  await screen.findByText('이 기기 알림이 꺼져 있습니다.');
  await user.click(enable()); await screen.findByText('기기 저장과 서버 해제에 실패했습니다. 이 기기 알림 끄기를 다시 시도하세요.');
  view.rerender(draw(false));
  f.state.storageFail = false; f.state.failedPath = ''; f.state.serverActive = true;
  view.rerender(draw(true));
  await screen.findByText('이 기기에서 알림을 받습니다.');
  expect(f.calls.at(-1)?.path).toBe('/api/push?device=B');
  await confirmOff(user); expect(f.calls.at(-1)).toEqual({ path: '/settings/push/unsubscribe', body: { device: 'B' } });
});

it.each(['browser', 'storage'] as const)('keeps removal retryable after %s cleanup failure', async failure => {
  const f = fixture(), user = await ready(f); await user.click(enable()); await screen.findByText('이 기기에서 알림을 받습니다.');
  f.state.unsubscribeOK = failure !== 'browser'; f.state.storageFail = failure === 'storage';
  await confirmOff(user);
  await screen.findByText(failure === 'browser' ? '서버 알림은 껐지만 브라우저 구독을 해제하지 못했습니다. 다시 시도하세요.' : '알림을 끄지 못했습니다. 다시 시도하세요.');
  expect(testButton().disabled).toBe(true); expect(disable().disabled).toBe(false);
  f.state.unsubscribeOK = true; f.state.storageFail = false; await confirmOff(user);
  expect(f.state.saved).toBeNull(); expect(f.state.subscribed).toBe(false); expect(disable().disabled).toBe(true);
});

it('locks pending actions and keeps focus and an open confirmation through SSE rows', async () => {
  const f = fixture(), user = await ready(f), pending = deferred<Response>(); f.state.held = pending.promise;
  await user.click(enable()); await user.click(enable());
  expect(f.calls.filter(call => call.body)).toHaveLength(1); expect(f.state.permissions).toBe(1);
  expect(enable().disabled).toBe(true); expect(testButton().disabled).toBe(true);
  f.state.held = null;
  await act(async () => pending.resolve(Response.json({ device: 'B' })));
  await user.click(disable());
  const dialog = await screen.findByRole('dialog'), focus = document.activeElement;
  act(() => f.store.rows({ source: 'A', tasks: [{ id: 'next' }] }));
  expect(screen.getByRole('dialog')).toBe(dialog); expect(document.activeElement).toBe(focus);
  await user.keyboard('{Escape}'); expect(f.calls.filter(call => call.body)).toHaveLength(1);
});
