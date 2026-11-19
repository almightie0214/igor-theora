import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Button, SmallLabelButton, IconButton, IconToggle } from './Button';
import type { ButtonVariant } from './Button';

it.each<ButtonVariant>(['secondary', 'primary', 'danger', 'dangerConfirm'])(
  'supports named %s text buttons with Enter and Space, disabling and busy state', async variant => {
    const user = userEvent.setup();
    let presses = 0;
    const props = { variant, onPress: () => { presses++; } };
    const { rerender } = render(<><Button {...props}>확정</Button><Button>다음</Button></>);
    const button = screen.getByRole('button', { name: '확정' });
    await user.tab();
    expect(document.activeElement).toBe(button);
    await user.keyboard('{Enter} ');
    expect(presses).toBe(2);
    rerender(<><Button {...props} isBusy>확정</Button><Button>다음</Button></>);
    expect(button.getAttribute('aria-busy')).toBe('true');
    expect(screen.getByRole('button', { name: '확정' })).toBe(button);
    await user.click(button);
    expect(presses).toBe(2);
    rerender(<><Button {...props} isDisabled>확정</Button><Button>다음</Button></>);
    await user.click(button);
    expect(presses).toBe(2);
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '다음' }));
  },
);

it('keeps the small label name and forwards a single press', async () => {
  let presses = 0;
  const props = { icon: 'retry' as const, onPress: () => { presses++; } };
  const { rerender } = render(<SmallLabelButton {...props}>재시도</SmallLabelButton>);
  const user = userEvent.setup();
  await user.tab();
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '재시도' }));
  await user.keyboard('{Enter} ');
  expect(presses).toBe(2);
  rerender(<SmallLabelButton {...props} isDisabled>재시도</SmallLabelButton>);
  await user.click(screen.getByRole('button', { name: '재시도' }));
  expect(presses).toBe(2);
});

it('provides an icon button name and keyboard tooltip, and dismisses it with Escape', async () => {
  let presses = 0;
  const user = userEvent.setup();
  const { rerender } = render(<IconButton label="복사" icon="copy" shortcut="Ctrl+C" onPress={() => { presses++; }} />);
  await user.tab();
  const button = screen.getByRole('button', { name: '복사' });
  expect(document.activeElement).toBe(button);
  expect((await screen.findByRole('tooltip')).textContent).toContain('복사');
  expect(screen.getByRole('tooltip').textContent).toContain('Ctrl+C');
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('tooltip')).toBeNull();
  expect(document.activeElement).toBe(button);
  await user.keyboard('{Enter} ');
  expect(presses).toBe(2);
  rerender(<IconButton label="복사" icon="copy" isBusy onPress={() => { presses++; }} />);
  expect(screen.getByRole('button', { name: '복사' }).getAttribute('aria-busy')).toBe('true');
  await user.click(button);
  expect(presses).toBe(2);
  rerender(<IconButton label="복사" icon="copy" isDisabled onPress={() => { presses++; }} />);
  await user.click(button);
  expect(presses).toBe(2);
});

it('announces icon toggle state, emits changed values, and respects disabled state', async () => {
  const changes: boolean[] = [];
  const user = userEvent.setup();
  const props = { label: '사용', icon: 'power' as const, onChange: (selected: boolean) => changes.push(selected) };
  const { rerender } = render(<IconToggle {...props} />);
  const button = screen.getByRole('button', { name: '사용' });
  await user.tab();
  expect(document.activeElement).toBe(button);
  expect(button.getAttribute('aria-pressed')).toBe('false');
  await user.keyboard(' ');
  expect(button.getAttribute('aria-pressed')).toBe('true');
  await user.keyboard('{Enter}');
  expect(changes).toEqual([true, false]);
  rerender(<IconToggle {...props} isDisabled />);
  expect(button.getAttribute('aria-pressed')).toBe('false');
  await user.click(button);
  await user.keyboard('{Enter} ');
  expect(changes).toEqual([true, false]);
});
