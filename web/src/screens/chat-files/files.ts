import { t } from '../../app/language';
import type { DraftFile, ImagePreview } from './types';

export const CHAT_FILE_ACCEPT = 'image/png,image/jpeg,text/*,.md,.go,.js,.ts,.json,.yaml,.yml,.toml,.sql,.css,.html,.txt,.log';
export const MAX_TEXT_BYTES = 256 * 1024;
export const MAX_TOTAL_BYTES = 10 * 1048576;
export const MAX_IMAGE_BYTES = 5 * 1048576;
export const isPhotoMime = (mime: string) => mime === 'image/png' || mime === 'image/jpeg';
export const formatAttachmentSize = (bytes: number) => bytes >= 1048576
  ? `${(bytes / 1048576).toFixed(1)} MiB` : `${(bytes / 1024).toFixed(1)} KiB`;

export function validateAttachmentName(name: string) {
  if (!name || new TextEncoder().encode(name).length > 200 || /[/\\\0]/.test(name)) {
    throw new Error(t('첨부 이름은 경로 구분자 없이 1–200 byte여야 합니다'));
  }
}
export function isSupportedTextFile(name: string, mime: string) {
  return mime.startsWith('text/') || /\.(md|go|js|ts|json|yaml|yml|toml|sql|css|html|txt|log)$/i.test(name);
}
export function validateTextBytes(bytes: Uint8Array) {
  try { new TextDecoder('utf-8', { fatal: true }).decode(bytes); }
  catch { throw new Error(t('text 파일은 UTF-8이어야 합니다')); }
  if (bytes.includes(0)) throw new Error(t('text 파일에는 NUL을 넣을 수 없습니다'));
}
export function encodeBytesBase64(bytes: Uint8Array) {
  let binary = '';
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}
export function validateBatchAddition(existing: readonly DraftFile[], candidate: DraftFile) {
  if (existing.length >= 5) throw new Error(t('첨부는 한 턴에 5개까지입니다'));
  const next = [...existing, candidate];
  const total = next.reduce((sum, file) => sum + file.bytes.length, 0);
  const text = next.filter(file => file.mime === 'text/plain').reduce((sum, file) => sum + file.bytes.length, 0);
  if (total > MAX_TOTAL_BYTES || text > MAX_TEXT_BYTES) {
    throw new Error(t('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다'));
  }
}
export async function buildDraftFile(name: string, mime: string, bytes: Uint8Array): Promise<DraftFile> {
  return {
    id: crypto.randomUUID(), name, mime, bytes, data: encodeBytesBase64(bytes),
    preview: isPhotoMime(mime) ? await createImagePreview(bytes, mime) : null,
  };
}
async function createImagePreview(bytes: Uint8Array, mime: string): Promise<ImagePreview> {
  const image = await createImageBitmap(new Blob([new Uint8Array(bytes)], { type: mime }));
  try {
    const scale = Math.min(1, 96 / Math.max(image.width, image.height));
    const width = Math.max(1, Math.round(image.width * scale));
    const height = Math.max(1, Math.round(image.height * scale));
    const canvas = document.createElement('canvas');
    canvas.width = width; canvas.height = height;
    const context = canvas.getContext('2d');
    if (!context) throw new Error(t('이미지 미리보기를 만들지 못했습니다'));
    context.drawImage(image, 0, 0, width, height);
    return { canvas, width, height };
  } finally { image.close(); }
}
async function normalizeImageBlob(file: Blob, mime: string): Promise<Blob> {
  let blob = file;
  const image = await createImageBitmap(file);
  try {
    const longest = Math.max(image.width, image.height);
    if (longest > 2000) {
      const canvas = document.createElement('canvas');
      canvas.width = Math.max(1, Math.round(image.width * 2000 / longest));
      canvas.height = Math.max(1, Math.round(image.height * 2000 / longest));
      const context = canvas.getContext('2d');
      if (!context) throw new Error(t('이미지를 줄이지 못했습니다'));
      context.drawImage(image, 0, 0, canvas.width, canvas.height);
      blob = await new Promise<Blob>((resolve, reject) => {
        canvas.toBlob(value => value ? resolve(value) : reject(new Error(t('이미지를 줄이지 못했습니다'))), mime, 0.9);
      });
    }
  } finally { image.close(); }
  if (blob.size > MAX_IMAGE_BYTES) throw new Error(t('이미지는 하나에 5 MiB까지입니다'));
  return blob;
}
export async function readChatFile(file: File): Promise<DraftFile> {
  validateAttachmentName(file.name);
  let blob: Blob = file, mime = file.type;
  if (isPhotoMime(mime)) blob = await normalizeImageBlob(file, mime);
  else {
    if (!isSupportedTextFile(file.name, mime)) throw new Error(t('text, png, jpeg 파일만 첨부할 수 있습니다'));
    mime = 'text/plain';
    if (blob.size > MAX_TEXT_BYTES) throw new Error(t('text 합계는 256 KiB까지입니다'));
  }
  const bytes = new Uint8Array(await blob.arrayBuffer());
  if (mime === 'text/plain') validateTextBytes(bytes);
  return buildDraftFile(file.name, mime, bytes);
}
export function extractPastedImages(clipboard: DataTransfer | null): File[] {
  const result: File[] = [];
  for (const item of clipboard?.items ?? []) {
    if (item.kind !== 'file' || !item.type.startsWith('image/')) continue;
    const file = item.getAsFile();
    if (file) result.push(file);
  }
  return result;
}

/** Capture one draft owner per selection, not whichever editor is visible when a read finishes.
 * The caller's commit persists that draft even while it is in the background. */
export type DraftFileTarget = {
  getFiles: () => readonly DraftFile[];
  commit: (files: readonly DraftFile[]) => void | Promise<void>;
  onError: (error: Error) => void;
  isValid?: () => boolean;
};
export class DraftFileQueue {
  private tail: Promise<void> = Promise.resolve();
  enqueue(incoming: Iterable<File>, target: DraftFileTarget): Promise<void> {
    const files = [...incoming];
    const job = this.tail.then(async () => {
      for (const file of files) {
        try {
          const decoded = await readChatFile(file);
          if (target.isValid && !target.isValid()) continue;
          const existing = target.getFiles();
          validateBatchAddition(existing, decoded);
          await target.commit([...existing, decoded]);
        } catch (error) {
          target.onError(error instanceof Error ? error : new Error(String(error)));
        }
      }
    });
    this.tail = job.catch(() => {});
    return job;
  }
  async whenIdle() {
    for (;;) {
      const current = this.tail;
      await current;
      if (current === this.tail) return;
    }
  }
}
