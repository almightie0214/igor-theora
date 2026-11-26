import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { avatarPNG } from './AvatarSettings';
import { mountAssistant } from './test-helpers';
import { deferred } from '../../data/test-helpers';

const restore: (() => void)[] = [];
afterEach(() => { restore.splice(0).reverse().forEach(fn => fn()); });
function replace(object: object, key: string, value: unknown) {
  const prior = Object.getOwnPropertyDescriptor(object, key);
  Object.defineProperty(object, key, { value, configurable: true, writable: true });
  restore.push(() => { if (prior) Object.defineProperty(object, key, prior); else Reflect.deleteProperty(object, key); });
}
function media(width = 640, height = 320) {
  const state = { closed: false, fail: false, empty: false, context: true }, draws: unknown[][] = [];
  replace(globalThis, 'createImageBitmap', async () => {
    if (state.fail) throw new Error('decode failed');
    return { width, height, close() { state.closed = true; } };
  });
  replace(HTMLCanvasElement.prototype, 'getContext', () => state.context ? { drawImage: (...args: unknown[]) => draws.push(args.slice(1)) } : null);
  replace(HTMLCanvasElement.prototype, 'toBlob', function(this: HTMLCanvasElement, callback: BlobCallback, type: string) {
    expect([this.width, this.height, type]).toEqual([256, 256, 'image/png']);
    callback(state.empty ? null : new Blob([new Uint8Array([137, 80, 78, 71])], { type }));
  });
  return { state, draws };
}
it.each([[640, 320, [160, 0, 320, 320]], [240, 480, [0, 120, 240, 240]]])('avatar crops %s×%s centrally, encodes PNG and closes its bitmap', async (width, height, crop) => {
  const env = media(width as number, height as number);
  const blob = await avatarPNG(new File(['jpeg'], 'photo.jpg', { type: 'image/jpeg' }));
  expect(env.draws).toEqual([[...crop as number[], 0, 0, 256, 256]]); expect(env.state.closed).toBe(true);
  expect(blob.type).toBe('image/png'); expect(new Uint8Array(await blob.arrayBuffer())).toEqual(new Uint8Array([137, 80, 78, 71]));
});
it.each(['type', 'decode', 'context', 'blob'])('avatar %s failure never produces upload bytes', async kind => {
  const env = media(); env.state.fail = kind === 'decode'; env.state.context = kind !== 'context'; env.state.empty = kind === 'blob';
  await expect(avatarPNG(new File(['x'], 'photo', { type: kind === 'type' ? 'image/svg+xml' : 'image/webp' }))).rejects.toThrow();
  if (kind === 'context' || kind === 'blob') expect(env.state.closed).toBe(true);
});
it('photo upload/deletion preserve other drafts, avoid follow-up GETs, retain errors and lock duplicate writes', async () => {
  media(); const f = mountAssistant(), user = userEvent.setup();
  await screen.findByRole('textbox', { name: '이름' });
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'unsaved' } });
  const input = f.container.querySelector<HTMLInputElement>('input[type=file]')!;
  f.calls.length = 0; f.state.status = 400;
  fireEvent.change(input, { target: { files: [new File(['png'], 'a.png', { type: 'image/png' })] } });
  await screen.findByText('save refused');
  expect(screen.getByRole('button', { name: '다시 시도' })).toBeTruthy();
  expect(f.calls).toHaveLength(1); expect(f.calls[0].path).toBe('/settings/assistant/avatar'); expect(f.calls[0].body).toBeInstanceOf(Blob);
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('unsaved');
  f.state.status = 200; const held = deferred<Response>(); f.state.post = held.promise;
  fireEvent.change(input, { target: { files: [new File(['webp'], 'b.webp', { type: 'image/webp' })] } });
  await waitFor(() => expect(f.calls).toHaveLength(2));
  expect(screen.getByRole('button', { name: '사진 바꾸기' }).hasAttribute('disabled')).toBe(true);
  fireEvent.change(input, { target: { files: [new File(['png'], 'c.png', { type: 'image/png' })] } });
  expect(f.calls).toHaveLength(2);
  await act(async () => held.resolve(Response.json({ saved: true }))); f.state.post = null;
  await screen.findByRole('img', { name: 'Theora' });
  await user.click(screen.getByRole('button', { name: '사진 삭제' }));
  const dialog = within(await screen.findByRole('dialog')); await user.click(dialog.getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(screen.queryByRole('img', { name: 'Theora' })).toBeNull());
  expect(f.calls[2]).toEqual({ path: '/settings/assistant/avatar/delete', method: 'POST', body: {} });
  expect(f.calls).toHaveLength(3); expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('unsaved');
});
