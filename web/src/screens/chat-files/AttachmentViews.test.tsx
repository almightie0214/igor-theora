import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useRef, useState } from 'react';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ApiClient } from '../../data/api';
import { ConsoleDataProvider } from '../../data/context';
import { ConsoleStore } from '../../data/store';
import { ToastProvider } from '../../parts/surfaces';
import { PhotoViewerProvider } from '../chat-photo';
import { ChatFileInput, DraftAttachmentList, LocalAttachmentList, SentAttachmentList } from './AttachmentViews';
import { DraftFileQueue, buildDraftFile } from './files';
import { deferred, mediaDoubles } from './test-helpers';
import type { DraftFile } from './types';

let media: ReturnType<typeof mediaDoubles>;
beforeEach(() => {
  media = mediaDoubles();
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
});
afterEach(() => { media.restore(); applyLanguage({ langCode: 'ko', languages: [], t: id => id }); });
function DraftHarness({ locked = false }: { locked?: boolean }) {
  const [files, setFiles] = useState<readonly DraftFile[]>([]), [error, setError] = useState('');
  const current = useRef<readonly DraftFile[]>([]);
  const [queue] = useState(() => new DraftFileQueue());
  const commit = (next: readonly DraftFile[]) => { current.current = next; setFiles(next); };
  return <ToastProvider><PhotoViewerProvider scope={{ source: 'A', chatId: 7 }}>
    <ChatFileInput isDisabled={locked} onFiles={incoming => { void queue.enqueue(incoming, {
      getFiles: () => current.current, commit, onError: error => setError(error.message),
    }); }} />
    <DraftAttachmentList files={files} error={error} isDisabled={locked} scope={{ source: 'A', chatId: 7 }}
      onRemove={index => commit(current.current.filter((_, i) => i !== index))} />
  </PhotoViewerProvider></ToastProvider>;
}
it('opens the picker with keyboard, accepts files, opens local photos, restores focus, and removes attachments', async () => {
  const user = userEvent.setup();
  const view = render(<DraftHarness />);
  const input = view.container.querySelector<HTMLInputElement>('input[type=file]')!;
  let selections = 0;
  input.addEventListener('click', () => { selections++; });
  await user.tab(); await user.keyboard('{Enter}');
  expect(selections).toBe(1);
  await act(async () => { fireEvent.change(input, { target: { files: [
    new File(['text'], 'note.txt', { type: 'text/plain' }),
    new File([new Uint8Array([1, 2])], 'one.png', { type: 'image/png' }),
    new File([new Uint8Array([3, 4])], 'two.jpg', { type: 'image/jpeg' }),
  ] } }); });
  expect(await screen.findByRole('img', { name: 'two.jpg' })).toBeTruthy();
  expect(screen.getByText('note.txt · 0.0 KiB')).toBeTruthy();
  const trigger = screen.getByRole('button', { name: '사진 보기 · two.jpg' });
  trigger.focus(); await user.keyboard(' ');
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  expect(within(dialog).getByText('2 / 2')).toBeTruthy();
  await waitFor(() => expect(media.state.reads.at(-1)).toEqual([3, 4]));
  await user.click(within(dialog).getByRole('button', { name: '이전 사진' }));
  await waitFor(() => expect(media.state.reads.at(-1)).toEqual([1, 2]));
  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(trigger);
  await user.click(screen.getByRole('button', { name: 'one.png 제거' }));
  expect(screen.queryByRole('button', { name: '사진 보기 · one.png' })).toBeNull();
  fireEvent.change(input, { target: { files: [new File(['bad'], 'bad.zip')] } });
  expect((await screen.findByRole('alert')).textContent).toBe('text, png, jpeg 파일만 첨부할 수 있습니다');
  view.rerender(<DraftHarness locked />);
  const attach = screen.getByRole('button', { name: '파일 첨부' });
  const remove = screen.getByRole('button', { name: 'two.jpg 제거' });
  expect(attach.getAttribute('aria-disabled')).toBe('true');
  expect(remove.getAttribute('aria-disabled')).toBe('true');
  await user.click(attach); expect(selections).toBe(1);
  await user.click(remove); expect(screen.getByRole('button', { name: 'two.jpg 제거' })).toBeTruthy();
});
it('keeps a local photo session through rerenders and resolves a replacement trigger on close', async () => {
  const user = userEvent.setup();
  const files = [await buildDraftFile('local.png', 'image/png', new Uint8Array([8, 9]))];
  const ui = (key: string) => <ToastProvider><PhotoViewerProvider scope={{ source: 'A', chatId: 7 }}>
    <LocalAttachmentList key={key} files={files} scope={{ source: 'A', chatId: 7 }}
      resolvePhotoTrigger={() => screen.queryByRole('button', { name: '사진 보기 · local.png', hidden: true })} />
  </PhotoViewerProvider></ToastProvider>;
  const view = render(ui('old'));
  await user.click(screen.getByRole('button', { name: '사진 보기 · local.png' }));
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  await waitFor(() => expect(media.state.reads.at(-1)).toEqual([8, 9]));
  view.rerender(ui('replacement'));
  expect(screen.getByRole('dialog', { name: '사진 보기' })).toBe(dialog);
  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '사진 보기 · local.png' }));
});
it('uses the context API for sent photo bytes, keeps file links, and displays failed photo reads', async () => {
  const user = userEvent.setup(), calls: string[] = [];
  const api = new ApiClient(async path => {
    calls.push(path);
    return path.includes('/12?') ? new Response('missing', { status: 404 }) : new Response(new Uint8Array([255, 128, 0]));
  });
  const items = [
    { id: 10, name: 'one.png', mime: 'image/png', size: 2048 },
    { id: 11, name: 'doc.txt', mime: 'text/plain', size: 512 },
    { id: 12, name: 'two.jpg', mime: 'image/jpeg', size: 4096 },
  ];
  render(<ConsoleDataProvider store={new ConsoleStore(api)}><ToastProvider>
    <PhotoViewerProvider scope={{ source: 'A', chatId: 7 }}>
      <SentAttachmentList items={items} source="A" scope={{ source: 'A', chatId: 7 }} />
    </PhotoViewerProvider>
  </ToastProvider></ConsoleDataProvider>);
  const link = screen.getByRole('link', { name: /doc.txt/ });
  expect(link.getAttribute('href')).toBe('/api/design/attachment/11?project=A');
  expect(link.getAttribute('target')).toBe('_blank');
  expect(calls).toEqual([]);
  await user.click(screen.getByRole('button', { name: '사진 보기 · one.png' }));
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  await waitFor(() => expect(media.state.reads.at(-1)).toEqual([255, 128, 0]));
  expect(calls).toEqual(['/api/design/attachment/10?project=A']);
  await user.click(within(dialog).getByRole('button', { name: '다음 사진' }));
  expect(await within(dialog).findByText('사진을 읽지 못했습니다')).toBeTruthy();
  expect(calls).toEqual(['/api/design/attachment/10?project=A', '/api/design/attachment/12?project=A']);
});
it('cancels a pending server photo read on viewer close rather than publishing a late decode', async () => {
  const user = userEvent.setup(), body = deferred<ArrayBuffer>(), entered = deferred<void>();
  let signal: AbortSignal | null | undefined;
  const api = new ApiClient(async (_, init) => {
    signal = init.signal;
    return { ok: true, arrayBuffer: () => { entered.resolve(); return body.promise; } } as Response;
  });
  render(<ConsoleDataProvider store={new ConsoleStore(api)}><ToastProvider><PhotoViewerProvider>
    <SentAttachmentList source="A" items={[{ id: 1, name: 'pending.png', mime: 'image/png', size: 2 }]} />
  </PhotoViewerProvider></ToastProvider></ConsoleDataProvider>);
  await user.click(screen.getByRole('button', { name: '사진 보기 · pending.png' }));
  await entered.promise;
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(signal?.aborted).toBe(true);
  await act(async () => { body.resolve(new Uint8Array([1, 2]).buffer); });
  expect(media.state.reads).toEqual([]);
});
