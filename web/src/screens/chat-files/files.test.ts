import { afterEach, beforeEach, expect, it } from 'vitest';
import { DraftFileQueue, MAX_IMAGE_BYTES, MAX_TEXT_BYTES, MAX_TOTAL_BYTES, buildDraftFile,
  encodeBytesBase64, extractPastedImages, formatAttachmentSize, isPhotoMime, isSupportedTextFile,
  readChatFile, validateAttachmentName, validateBatchAddition, validateTextBytes } from './files';
import { bubbleMediaGroups } from './media';
import { deferred, mediaDoubles } from './test-helpers';
import type { DraftFile } from './types';

let media: ReturnType<typeof mediaDoubles>;
beforeEach(() => { media = mediaDoubles(); });
afterEach(() => { media.restore(); });

it.each([['image/png', true], ['image/jpeg', true], ['image/gif', false], ['image/webp', false], ['text/plain', false]])(
  'classifies photo MIME %s', (mime, expected) => { expect(isPhotoMime(mime as string)).toBe(expected); },
);
it.each([[0, '0.0 KiB'], [512, '0.5 KiB'], [1024, '1.0 KiB'], [1048576, '1.0 MiB'], [2621440, '2.5 MiB']])(
  'formats attachment bytes %s', (bytes, expected) => { expect(formatAttachmentSize(bytes as number)).toBe(expected); },
);
it.each([
  ['readme.md', '', true], ['main.GO', '', true], ['app.ts', '', true], ['app.tsx', '', false],
  ['other', 'text/plain', true], ['archive.zip', 'application/zip', false],
])('classifies text file %s', (name, mime, expected) => { expect(isSupportedTextFile(name as string, mime as string)).toBe(expected); });
it('validates names by UTF-8 bytes and forbids path separators and NUL', () => {
  for (const good of ['note.txt', 'a'.repeat(200), '가'.repeat(66)]) expect(() => validateAttachmentName(good)).not.toThrow();
  for (const bad of ['', 'a'.repeat(201), '가'.repeat(67), 'dir/file', 'dir\\file', 'nul\0name']) {
    expect(() => validateAttachmentName(bad)).toThrow('첨부 이름은 경로 구분자 없이 1–200 byte여야 합니다');
  }
});
it('validates UTF-8 and NUL independently and preserves raw bytes in base64', async () => {
  const bytes = new TextEncoder().encode('한글\n👩‍💻');
  expect(() => validateTextBytes(bytes)).not.toThrow();
  expect(() => validateTextBytes(new Uint8Array([255, 254]))).toThrow('text 파일은 UTF-8이어야 합니다');
  expect(() => validateTextBytes(new Uint8Array([65, 0, 66]))).toThrow('text 파일에는 NUL을 넣을 수 없습니다');
  const file = await readChatFile(new File([bytes], 'note.md'));
  expect(file.mime).toBe('text/plain');
  expect(file.preview).toBeNull();
  expect(file.bytes).toEqual(bytes);
  expect(file.data).toBe(encodeBytesBase64(bytes));
  expect(encodeBytesBase64(new Uint8Array([0, 255, 128]))).toBe('AP+A');
});
it('enforces count and total byte limits including the exact accepted boundaries', async () => {
  const small = await buildDraftFile('small.txt', 'text/plain', new Uint8Array(1));
  const text = { ...small, bytes: new Uint8Array(MAX_TEXT_BYTES) };
  const image = { ...small, mime: 'image/png', bytes: new Uint8Array(MAX_TOTAL_BYTES - MAX_TEXT_BYTES) };
  expect(() => validateBatchAddition([image], text)).not.toThrow();
  expect(() => validateBatchAddition([text], small)).toThrow('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다');
  expect(() => validateBatchAddition([{ ...image, bytes: new Uint8Array(MAX_TOTAL_BYTES) }], small))
    .toThrow('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다');
  expect(() => validateBatchAddition([small, small, small, small], small)).not.toThrow();
  expect(() => validateBatchAddition([small, small, small, small, small], small)).toThrow('첨부는 한 턴에 5개까지입니다');
});
it('groups media in pairs and ends a photo row at a file without reordering', () => {
  const photo = (id: number) => ({ id, mime: 'image/png' });
  const file = { id: 4, mime: 'text/plain' };
  const items = [photo(1), photo(2), photo(3), file, photo(5)];
  expect(bubbleMediaGroups(items)).toEqual([[items[0], items[1]], [items[2]], [file], [items[4]]]);
  expect(bubbleMediaGroups([])).toEqual([]);
});
it('selects only pasted image file items, leaving plain clipboard text alone', () => {
  const image = new File(['image'], 'paste.png', { type: 'image/png' });
  const items = [
    { kind: 'string', type: 'text/plain', getAsFile: () => null },
    { kind: 'file', type: 'text/plain', getAsFile: () => new File(['t'], 'note.txt') },
    { kind: 'file', type: 'image/png', getAsFile: () => image },
    { kind: 'file', type: 'image/jpeg', getAsFile: () => null },
  ];
  expect(extractPastedImages({ items } as unknown as DataTransfer)).toEqual([image]);
  expect(extractPastedImages(null)).toEqual([]);
});
it('resizes large images with aspect ratio, builds previews and closes decoded bitmaps', async () => {
  media.state.width = 4000; media.state.height = 1000;
  const result = await readChatFile(new File(['raw'], 'wide.png', { type: 'image/png' }));
  expect(media.state.draws).toEqual([{ width: 2000, height: 500 }, { width: 96, height: 24 }]);
  expect(result.bytes.length).toBe(4);
  expect(result.preview?.width).toBe(96);
  expect(media.state.closed).toBe(2);
});
it('keeps small image bytes unchanged without upscaling', async () => {
  media.state.width = 1; media.state.height = 1;
  const bytes = new Uint8Array([12, 34]);
  const file = await readChatFile(new File([bytes], 'tiny.jpg', { type: 'image/jpeg' }));
  expect(file.bytes).toEqual(bytes);
  expect(file.preview?.width).toBe(1);
  expect(file.preview?.height).toBe(1);
});
it.each([
  ['text-size', 'text 합계는 256 KiB까지입니다'], ['image-size', '이미지는 하나에 5 MiB까지입니다'],
  ['unsupported', 'text, png, jpeg 파일만 첨부할 수 있습니다'], ['decode', 'decode failed'],
  ['resize', '이미지를 줄이지 못했습니다'], ['preview', '이미지 미리보기를 만들지 못했습니다'],
])('rejects %s failures', async (kind, message) => {
  let file = new File(['raw'], 'image.png', { type: 'image/png' });
  if (kind === 'text-size') file = new File([new Uint8Array(MAX_TEXT_BYTES + 1)], 'large.txt', { type: 'text/plain' });
  if (kind === 'image-size') { media.state.width = 3000; media.state.blobBytes = MAX_IMAGE_BYTES + 1; }
  if (kind === 'unsupported') file = new File(['bin'], 'archive.zip', { type: 'application/zip' });
  if (kind === 'decode') media.state.failDecode = true;
  if (kind === 'resize') { media.state.width = 3000; media.state.nullBlob = true; }
  if (kind === 'preview') media.state.nullContext = true;
  await expect(readChatFile(file)).rejects.toThrow(message);
});
it('serializes selections, retains the captured draft owner, validates in background, and continues after failure', async () => {
  const queue = new DraftFileQueue(), entered = deferred<void>(), release = deferred<void>();
  const errors: string[] = [], saved: string[] = [];
  let files: readonly DraftFile[] = [];
  media.state.beforeDecode = async () => { entered.resolve(); await release.promise; };
  let visibleOwner = 'A';
  const owner = visibleOwner;
  const target = {
    getFiles: () => files,
    commit: (next: readonly DraftFile[]) => { files = next; saved.push(`${owner}:${next.at(-1)!.name}`); },
    onError: (error: Error) => { errors.push(error.message); },
  };
  const first = queue.enqueue([new File(['image'], 'one.png', { type: 'image/png' })], target);
  await entered.promise;
  visibleOwner = 'B';
  const second = queue.enqueue([new File(['bad'], 'bad.zip'), new File(['text'], 'two.txt', { type: 'text/plain' })], target);
  expect(saved).toEqual([]);
  release.resolve();
  await Promise.all([first, second, queue.whenIdle()]);
  expect(visibleOwner).toBe('B');
  expect(saved).toEqual(['A:one.png', 'A:two.txt']);
  expect(errors).toEqual(['text, png, jpeg 파일만 첨부할 수 있습니다']);
  await queue.enqueue(Array.from({ length: 4 }, (_, i) => new File(['t'], `${i}.txt`)), target);
  expect(files).toHaveLength(5);
  expect(errors.at(-1)).toBe('첨부는 한 턴에 5개까지입니다');
});
it('discards an edit selection when the original edit owner is no longer valid', async () => {
  const queue = new DraftFileQueue();
  let commits = 0;
  await queue.enqueue([new File(['t'], 'note.txt')], {
    getFiles: () => [], isValid: () => false,
    commit: () => { commits++; }, onError: error => { throw error; },
  });
  expect(commits).toBe(0);
});
