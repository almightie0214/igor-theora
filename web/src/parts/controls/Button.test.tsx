import { render, screen } from '@testing-library/react';
import { ButtonContext, ToggleButtonContext } from 'react-aria-components';
import { createRef } from 'react';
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
    rerender(<><Button {...props}>확정</Button><Button>다음</Button></>);
    expect(screen.getByRole('button', { name: '확정' })).toBe(button);
    await user.click(button); expect(presses).toBe(3);
    expect(document.activeElement).toBe(button);
    await user.keyboard('{Enter} '); expect(presses).toBe(5);
    rerender(<><Button {...props} isBusy>확정</Button><Button>다음</Button></>);
    await user.click(button); expect(presses).toBe(5);
    rerender(<><Button {...props}>확정</Button><Button>다음</Button></>);
    await user.click(button); expect(presses).toBe(6);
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
  rerender(<SmallLabelButton {...props}>재시도</SmallLabelButton>);
  const button = screen.getByRole('button', { name: '재시도' });
  await user.click(button); expect(presses).toBe(3);
  expect(document.activeElement).toBe(button);
  await user.keyboard('{Enter} '); expect(presses).toBe(5);
  rerender(<SmallLabelButton {...props} isBusy>재시도</SmallLabelButton>);
  await user.click(button); expect(presses).toBe(5);
  rerender(<SmallLabelButton {...props}>재시도</SmallLabelButton>);
  expect(screen.getByRole('button', { name: '재시도' })).toBe(button);
  await user.click(button); expect(presses).toBe(6);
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
  rerender(<IconButton label="복사" icon="copy" onPress={() => { presses++; }} />);
  expect(screen.getByRole('button', { name: '복사' })).toBe(button);
  await user.click(button); expect(presses).toBe(3);
  expect(document.activeElement).toBe(button);
  await user.keyboard('{Enter} '); expect(presses).toBe(5);
  rerender(<IconButton label="복사" icon="copy" isBusy onPress={() => { presses++; }} />);
  await user.click(button); expect(presses).toBe(5);
  rerender(<IconButton label="복사" icon="copy" onPress={() => { presses++; }} />);
  await user.click(button); expect(presses).toBe(6);
});

it.each(['text', 'small', 'icon', 'toggle'])('preserves inherited disabled state, capture handlers, refs and native identity for %s', async kind => {
  const user = userEvent.setup(), ref = createRef<HTMLButtonElement>();
  let presses = 0, localCapture = 0, contextCapture = 0;
  const props = { ref, onPress: () => { presses++; }, onPointerDownCapture: () => { localCapture++; } };
  const context = { onPointerDownCapture: () => { contextCapture++; } };
  const button = kind === 'text' ? <Button {...props}>Send</Button> : kind === 'small' ? <SmallLabelButton {...props}>Send</SmallLabelButton>
    : kind === 'icon' ? <IconButton {...props} icon="send" label="Send" /> : <IconToggle {...props} icon="power" label="Send"
      render={domProps => <button {...domProps} data-custom-render="true" />} />;
  const view = (disabled: boolean) => <ButtonContext value={{ ...context, isDisabled: disabled }}>
    <ToggleButtonContext value={{ ...context, isDisabled: disabled }}>{button}</ToggleButtonContext></ButtonContext>;
  const mounted = render(view(true)); const node = screen.getByRole('button', { name: 'Send' });
  expect(ref.current).toBe(node); expect(node.hasAttribute('disabled')).toBe(true);
  await user.click(node); expect(presses).toBe(0);
  const beforeContext = contextCapture;
  mounted.rerender(view(false)); expect(screen.getByRole('button', { name: 'Send' })).toBe(node);
  await user.click(node); expect(presses).toBe(1);
  expect(localCapture).toBe(1); expect(contextCapture - beforeContext).toBe(1);
  expect(ref.current).toBe(node); expect(document.activeElement).toBe(node);
  if (kind === 'toggle') expect(node.getAttribute('data-custom-render')).toBe('true');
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
  rerender(<IconToggle {...props} />);
  expect(screen.getByRole('button', { name: '사용' })).toBe(button);
  await user.click(button); expect(changes).toEqual([true, false, true]);
  expect(button.getAttribute('aria-pressed')).toBe('true');
  expect(document.activeElement).toBe(button);
  await user.keyboard('{Enter} '); expect(changes).toEqual([true, false, true, false, true]);
});
