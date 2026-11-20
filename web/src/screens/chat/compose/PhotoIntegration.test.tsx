import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { buildDraftFile } from '../../chat-files';
import { mediaDoubles } from '../../chat-files/test-helpers';
import { composeFixture, MemoryStorage } from './test-helpers';
import { composeKey } from './actions';
import { emptyDraft } from './storage';
import type { Draft } from './storage';

let media: ReturnType<typeof mediaDoubles>;
beforeEach(() => { media = mediaDoubles(); });
afterEach(() => media.restore());
class MediaStorage extends MemoryStorage {
  // Injected storage retains immutable values; native IndexedDB serialization is covered by e2e.
  async save(key: string, value: Draft) { this.values.set(key, value); }
}
async function viewPhoto(user: ReturnType<typeof userEvent.setup>) {
  const trigger = screen.getByRole('button', { name: '사진 보기 · photo.png' });
  await user.click(trigger);
  const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  await within(dialog).findByRole('img', { name: 'photo.png' });
  expect(screen.getAllByRole('dialog', { name: '사진 보기' })).toHaveLength(1);
  await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(trigger);
}
it('adds, views and closes an image through the default ChatPane and restores the image draft in a new owner', async () => {
  const storage = new MediaStorage(), f = composeFixture(undefined, storage), mounted = f.mount(), user = userEvent.setup();
  const input = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false)); await user.type(input, 'keep photo');
  await user.upload(mounted.container.querySelector<HTMLInputElement>('input[type=file]')!, new File([new Uint8Array([1, 2, 3])], 'photo.png', { type: 'image/png' }));
  await screen.findByRole('button', { name: 'photo.png 제거' }); await viewPhoto(user);
  const key = composeKey(f.props.target, 7); await waitFor(() => expect(storage.values.get(key)?.files).toHaveLength(1));
  mounted.unmount(); const reopened = composeFixture(undefined, storage); reopened.mount();
  await screen.findByRole('button', { name: 'photo.png 제거' }); await viewPhoto(user);
  expect((screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement).value).toBe('keep photo');
  expect(reopened.writes()).toHaveLength(0);
});
it.each(['paste', 'stored', 'queued'] as const)('uses the same image viewing boundary for %s input', async mode => {
  const f = composeFixture(async path => path.startsWith('/api/design/attachment') ? new Response(new Uint8Array([1, 2, 3])) : Response.json({ roles: {}, models: {} }), new MediaStorage());
  const file = await buildDraftFile('photo.png', 'image/png', new Uint8Array([1, 2, 3]));
  if (mode === 'stored') f.storage.values.set(composeKey(f.props.target, 7), { ...emptyDraft(), files: [file] });
  const detail = { ...f.props.detail.data!, turns: mode === 'queued' ? [{ id: 9, delivery: 'queued', edit_version: 2,
    attachments: [{ id: 3, name: 'photo.png', mime: 'image/png', size: 3 }] }] : [] };
  const mounted = f.mount({ detail: { phase: 'ready', fresh: true, data: detail } }), user = userEvent.setup();
  const input = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  if (mode === 'paste') fireEvent.paste(input, { clipboardData: { items: [{ kind: 'file', type: 'image/png', getAsFile: () => new File([new Uint8Array(file.bytes)], file.name, { type: file.mime }) }] } });
  if (mode === 'queued') await user.click(screen.getByRole('button', { name: '수정' }));
  await screen.findByRole('button', { name: 'photo.png 제거' });
  // Queued photos also appear in the transcript; open the composer copy.
  const trigger = within(mounted.container.querySelector('.chat-compose-seat') as HTMLElement).getByRole('button', { name: '사진 보기 · photo.png' });
  await user.click(trigger); const dialog = await screen.findByRole('dialog', { name: '사진 보기' });
  await within(dialog).findByRole('img', { name: 'photo.png' }); await user.click(within(dialog).getByRole('button', { name: '닫기' }));
  expect(document.activeElement).toBe(trigger); expect(f.writes()).toHaveLength(0);
});
