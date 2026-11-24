import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import type { ModelChoice } from '../../chat-models';
import { composeFixture, deferred } from './test-helpers';

const descriptor = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'showPopover');
beforeEach(() => { window.innerWidth = 1440; Object.defineProperty(HTMLElement.prototype, 'showPopover', { configurable: true, value() {} }); });
afterEach(() => {
  if (descriptor) Object.defineProperty(HTMLElement.prototype, 'showPopover', descriptor);
  else Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
});
const settings = {
  roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
  models: { codex: [
    { id: 'Beta', reasoning_efforts: ['low', 'high'], service_tiers: [{ id: 'priority' }] },
    { id: 'Alpha', reasoning_efforts: ['low'], service_tiers: [] },
  ] },
};
const trigger = () => screen.getByRole('button', { name: /^모델 codex\// });
type Control = 'model' | 'effort' | 'fast';
async function choose(control: Control, user: ReturnType<typeof userEvent.setup>) {
  if (!screen.queryByRole('dialog', { name: '모델 선택' })) await user.click(trigger());
  if (control === 'model') {
    await user.click(screen.getByRole('button', { name: /^(Beta|Alpha)$/ }));
    await user.click(screen.getByRole('option', { name: 'codex / Alpha' }));
  } else if (control === 'effort') {
    const slider = screen.getByRole('slider', { name: '추론 강도' }); slider.focus();
    await user.keyboard((slider as HTMLInputElement).value === '0' ? '{ArrowRight}' : '{ArrowLeft}');
  } else await user.click(screen.getByRole('button', { name: 'Fast: 추가 사용량이 생길 수 있습니다.' }));
}
function fixture() {
  let reply = deferred<Response>();
  const f = composeFixture(async (_path, init) => init.method === 'POST' ? reply.promise : Response.json(settings));
  const resolve = async (status: number) => {
    const model = f.writes().at(-1)?.body?.model as ModelChoice;
    await act(async () => reply.resolve(Response.json({ model, error: 'model save failed' }, { status })));
    reply = deferred<Response>();
  };
  return { ...f, resolve };
}
it.each([
  ['model', 'settled'], ['effort', 'settled'], ['fast', 'settled'],
  ['model', 'pending'], ['effort', 'pending'], ['fast', 'pending'],
] as const)('guards reload after %s save fails (%s), preserves selection on cancel and clears only on a successful save', async (control, timing) => {
  const f = fixture(), mounted = f.mount(), user = userEvent.setup();
  await screen.findByRole('button', { name: /^모델 codex\/Beta/ });
  await choose(control, user); await waitFor(() => expect(f.writes()).toHaveLength(1));
  const selected = f.writes()[0].body?.model as ModelChoice;
  if (timing === 'pending') {
    await user.click(screen.getByRole('button', { name: 'Reload' })); expect(f.reloaded()).toBe(0);
    expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
  }
  await f.resolve(400);
  if (timing === 'settled') { await screen.findByText('model save failed'); await user.click(screen.getByRole('button', { name: 'Reload' })); }
  await screen.findByRole('dialog', { name: '새로고침' }); expect(f.reloaded()).toBe(0);
  await user.click(screen.getByRole('button', { name: '취소' }));
  expect(trigger().textContent).toContain(`${selected.model} · ${selected.effort}`);
  if (control === 'fast') {
    if (!screen.queryByRole('dialog', { name: '모델 선택' })) await user.click(trigger());
    expect(screen.getByRole('button', { name: 'Fast: 추가 사용량이 생길 수 있습니다.' }).getAttribute('aria-pressed')).toBe('true');
  }
  mounted.hide(true); await user.click(screen.getByRole('button', { name: 'Reload' }));
  await screen.findByRole('dialog', { name: '새로고침' }); await user.click(screen.getByRole('button', { name: '취소' })); mounted.hide(false);
  expect(trigger().textContent).toContain(selected.model); expect(f.reloaded()).toBe(0);
  await choose(control, user); await waitFor(() => expect(f.writes()).toHaveLength(2)); await f.resolve(200);
  // Close the settings surface so the reload check is about saved model work, not an open panel.
  if (screen.queryByRole('dialog', { name: '모델 선택' })) await user.keyboard('{Escape}');
  await user.click(screen.getByRole('button', { name: 'Reload' })); await waitFor(() => expect(f.reloaded()).toBe(1));
  expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
});
it('does not confuse a new room default send-model projection with an unsaved model setting', async () => {
  const f = fixture(); f.mount({ target: { kind: 'new', project: 'B' }, detail: { phase: 'unread', fresh: false } });
  await screen.findByRole('button', { name: /^모델 codex\/Beta/ });
  await userEvent.setup().click(screen.getByRole('button', { name: 'Reload' }));
  await waitFor(() => expect(f.reloaded()).toBe(1)); expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull(); expect(f.writes()).toHaveLength(0);
});
it('revalidates /api/settings when a preserved composer becomes visible again and does not retry a failed revalidation until re-entry', async () => {
  let current = settings, fail = false;
  const f = composeFixture(async () => fail ? Response.json({ error: 'settings down' }, { status: 500 }) : Response.json(current)), user = userEvent.setup();
  const mounted = f.mount({ target: { kind: 'new', project: 'B' }, detail: { phase: 'unread', fresh: false } });
  await screen.findByRole('button', { name: /^모델 codex\/Beta/ });
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1);
  mounted.hide(true);
  fail = true;
  mounted.hide(false);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  await act(async () => { await Promise.resolve(); });
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2);
  mounted.hide(true);
  fail = false;
  current = {
    ...settings,
    models: { codex: [...settings.models.codex, { id: 'Gamma', reasoning_efforts: ['low'], service_tiers: [] }] },
  };
  mounted.hide(false);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(3));
  await user.click(trigger());
  await user.click(screen.getByRole('button', { name: 'Beta' }));
  await screen.findByRole('option', { name: 'codex / Gamma' });
});
