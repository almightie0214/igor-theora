import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Button, TextInput } from '../controls';
import { ConfirmDialog, Dialog } from './Dialog';
import { ToastProvider, useToasts } from './Toast';
import { ToastStore } from './toast-store';
import { Menu } from './Menu';
import { useState } from 'react';

it('contains Tab focus, preserves a draft during rerender, closes with Escape and returns focus', async () => {
  const user = userEvent.setup();
  const view = () => <><Button>외부</Button><Dialog trigger={<Button>만들기</Button>} title="Goal 만들기">
    <TextInput label="제목" /><Button>본문 동작</Button>
  </Dialog></>;
  const { rerender } = render(view());
  const trigger = screen.getByRole('button', { name: '만들기' });
  await user.click(trigger);
  const dialog = screen.getByRole('dialog', { name: 'Goal 만들기' }), input = within(dialog).getByRole('textbox');
  await user.type(input, '쓰던 글');
  rerender(view());
  expect(within(dialog).getByRole('textbox')).toBe(input);
  expect((input as HTMLInputElement).value).toBe('쓰던 글');
  for (let i = 0; i < 6; i++) { await user.tab(); expect(dialog.contains(document.activeElement)).toBe(true); }
  await user.tab({ shift: true }); expect(dialog.contains(document.activeElement)).toBe(true);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it('requires a separate destructive confirmation, defaults to cancel, and retains failure inside the dialog', async () => {
  const user = userEvent.setup();
  let calls = 0, release: (() => void) | undefined;
  const pending = new Promise<void>(resolve => { release = resolve; });
  render(<ConfirmDialog trigger={<Button variant="danger">삭제</Button>} title="Goal 삭제" description="Goal을 지웁니다."
    confirmLabel="지우기" onConfirm={async () => { calls++; if (calls === 1) throw new Error('삭제 실패'); await pending; }} />);
  const trigger = screen.getByRole('button', { name: '삭제' });
  await user.click(trigger); expect(calls).toBe(0);
  // Entering from the dialog's initial container focus reaches the safe action first.
  await user.tab();
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '취소' })));
  await user.keyboard('{Enter}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(calls).toBe(0);
  await user.click(trigger);
  await user.click(screen.getByRole('button', { name: '지우기' }));
  const dialog = screen.getByRole('dialog');
  expect(within(dialog).getByRole('alert').textContent).toContain('삭제 실패');
  const confirm = screen.getByRole('button', { name: '지우기' });
  await user.click(confirm); await user.click(confirm); await user.keyboard('{Escape}');
  expect(calls).toBe(2); expect(screen.getByRole('dialog')).toBe(dialog);
  release!();
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it('moves the single toast list inside the active modal and back without losing existing notices', async () => {
  const store = new ToastStore();
  function ShowNotice() {
    const notices = useToasts();
    return <Button onPress={() => notices.show({ title: '모달 안 실패' })}>실패</Button>;
  }
  const user = userEvent.setup();
  render(<ToastProvider store={store}><Dialog trigger={<Button>열기</Button>} title="작성"><ShowNotice /></Dialog></ToastProvider>);
  act(() => store.show({ title: '기존 오류' }));
  const original = await screen.findByRole('alert');
  await user.click(screen.getByRole('button', { name: '열기' }));
  const dialog = screen.getByRole('dialog');
  expect(dialog.contains(original)).toBe(true);
  await user.click(within(dialog).getByRole('button', { name: '실패' }));
  expect(within(dialog).getAllByRole('alert')).toHaveLength(2);
  expect(screen.getAllByRole('region', { name: '알림' })).toHaveLength(1);
  await user.click(within(dialog).getAllByRole('button', { name: '알림 닫기' })[1]);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(await screen.findByRole('alert')).toBe(original);
});

it('supports a controlled dialog and lets a nested menu own the first Escape', async () => {
  function Example() {
    const [open, setOpen] = useState(false);
    return <Dialog isOpen={open} onOpenChange={setOpen} title="부모" trigger={<Button>열기</Button>}>
      <Menu label="안쪽 메뉴" trigger={<Button>메뉴</Button>} items={[{ id: 'a', label: '선택' }]} />
    </Dialog>;
  }
  const user = userEvent.setup();
  render(<Example />);
  const opener = screen.getByRole('button', { name: '열기' });
  await user.click(opener);
  const dialog = screen.getByRole('dialog', { name: '부모' }), trigger = within(dialog).getByRole('button', { name: '메뉴' });
  await user.click(trigger);
  expect(screen.getByRole('menu', { name: '안쪽 메뉴' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(screen.getByRole('dialog', { name: '부모' })).toBe(dialog);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(opener));
});
