import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { entry, initial, mount } from './test-helpers';

it('saves chosen model abilities without erasing existing manual values, and makes the choice available to roles', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(screen.getByRole('button', { name: '쓰는 모델만' }));
  const checkbox = screen.getByRole('checkbox', { name: 'codex:extra' });
  await user.click(checkbox); await act(() => f.controller.flush());
  const payload = f.posts().at(-1)!.body;
  expect(payload.shown).toContain('codex:extra');
  expect((payload.capabilities as Record<string, unknown>)['codex:extra']).toEqual({ context_tokens: 200, reasoning_efforts: ['low', 'high'], service_tiers: null });
  expect((payload.capabilities as Record<string, { context_tokens: number }>)['codex:unknown'].context_tokens).toBe(300);
  expect(within(checkbox.closest('tr')!).queryByRole('button', { name: '창 지정' })).toBeNull();
  await user.click(within(screen.getByRole('grid', { name: '역할별 모델' })).getByRole('button', { name: 'sol 모델' }));
  expect(screen.getByRole('option', { name: 'extra' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await user.click(checkbox); await act(() => f.controller.flush());
  expect(f.posts().at(-1)!.body.shown).not.toContain('codex:extra');
});
it('keeps saved models editable when the first catalog read fails without presenting manual abilities as provider facts', async () => {
  const f = await mount(initial(), f => { f.state.read = Promise.resolve(Response.json({ error: 'first catalog failed' }, { status: 500 })); });
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  const row = screen.getByRole('checkbox', { name: 'codex:sol' }).closest('tr')!;
  expect(screen.getAllByText(/목록을 받지 못함 · 설정값만/).length).toBeGreaterThan(0);
  await user.click(within(row).getByRole('button', { name: '창 지정' }));
  expect((screen.getByRole('textbox', { name: 'sol 컨텍스트 창 (토큰)' }) as HTMLInputElement).value).toBe('100');
  expect(screen.getByRole('checkbox', { name: 'high' })).toBeTruthy();
  expect(f.posts()).toHaveLength(0);
  await user.keyboard('{Escape}');
});
it.each([{ levels: ['high'] }, { levels: ['low'] }, { levels: [] }])('keeps a $levels effort list honest and only offers a real replacement', async ({ levels }) => {
  const data = initial(); data.models = { codex: [{ id: 'sol', reasoning_efforts: levels }] };
  const f = await mount(data), user = userEvent.setup();
  const row = within(screen.getByRole('grid', { name: '역할별 모델' })).getByRole('row', { name: /sol 모델/ });
  expect(within(row).queryByRole('slider')).toBeNull();
  if (levels[0] === 'low') {
    await user.click(within(row).getByRole('button', { name: '추론 강도 · low' })); await act(() => f.controller.flush());
    expect(f.posts().at(-1)!.body.entries).toEqual([entry('sol', 'low')]);
  } else {
    expect(row.textContent).toContain(levels.length ? 'high' : '강도 미지원');
    expect(f.posts()).toHaveLength(0);
  }
});
it('Alt+arrows change only the saved role chain and refuse moves while sorted', async () => {
  const data = initial(); data.roles = { ...data.roles, implementer: [entry(), entry('unknown')] };
  const f = await mount(data), user = userEvent.setup(), table = screen.getByRole('grid', { name: '역할별 모델' });
  const trigger = within(table).getByRole('button', { name: 'sol 모델' });
  await user.click(trigger); await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement === trigger).toBe(true));
  await user.keyboard('{Alt>}{ArrowDown}{/Alt}'); await act(() => f.controller.flush());
  expect(f.posts().at(-1)!.body.entries).toEqual([entry('unknown'), entry()]);
  await user.click(within(table).getByRole('button', { name: 'provider' }));
  const count = f.posts().length;
  const sortedTrigger = within(table).getByRole('button', { name: 'sol 모델' }); sortedTrigger.focus();
  await user.keyboard('{Alt>}{ArrowUp}{/Alt}'); await act(() => f.controller.flush());
  expect(f.posts()).toHaveLength(count);
});
