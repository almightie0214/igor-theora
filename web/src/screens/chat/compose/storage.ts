import { createContext } from 'react';
import type { DraftFile } from '../../chat-files';
import type { Target } from '../../workspace/navigation';
import type { ModelChoice } from '../../chat-models';

export type Payload = { text: string; request_id: string; mode?: 'send' | 'queue' | 'steer'; accepts_choices: boolean;
  attachments: { name: string; mime: string; data: string }[]; model?: ModelChoice };
export type LocalRequest = { payload: Payload; target: Target; chat?: number; files: readonly DraftFile[];
  state: 'sending' | 'uncertain' | 'rejected'; reason: string; at: string };
export type Edit = { id: number; edit_version: number };
export type EditRequest = { payload: Payload; target: Edit; generation: number; files: readonly DraftFile[] };
export type Draft = { text: string; files: readonly DraftFile[]; requests: readonly LocalRequest[];
  edit?: Edit; editRequest?: EditRequest; start: number; end: number; generation: number };
export const emptyDraft = (): Draft => ({ text: '', files: [], requests: [], start: 0, end: 0, generation: 0 });
export interface ComposeStorage { load(key: string): Promise<Draft | undefined>; save(key: string, value: Draft): Promise<void> }

/** Draft and outbox share an atomic record so a crash cannot discard text without its request. */
export class BrowserComposeStorage implements ComposeStorage {
  private database?: Promise<IDBDatabase>;
  private open() {
    return this.database ??= new Promise((resolve, reject) => {
      const request = indexedDB.open('theora-react-compose', 1);
      request.onupgradeneeded = () => request.result.createObjectStore('drafts');
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => { this.database = undefined; reject(request.error); };
    });
  }
  private async transaction(mode: IDBTransactionMode, key: string, value?: Draft): Promise<Draft | undefined> {
    const db = await this.open();
    return new Promise((resolve, reject) => {
      const tx = db.transaction('drafts', mode), store = tx.objectStore('drafts');
      const request = mode === 'readonly' ? store.get(key) : store.put(value, key);
      tx.oncomplete = () => resolve(mode === 'readonly' ? request.result : undefined);
      tx.onerror = () => reject(tx.error); tx.onabort = () => reject(tx.error);
    });
  }
  load(key: string) { return this.transaction('readonly', key); }
  async save(key: string, value: Draft) {
    const files = (items: readonly DraftFile[]) => items.map(file => ({ ...file, preview: null }));
    await this.transaction('readwrite', key, { ...value, files: files(value.files),
      requests: value.requests.map(request => ({ ...request, files: files(request.files) })),
      editRequest: value.editRequest && { ...value.editRequest, files: files(value.editRequest.files) } });
  }
}
export const ComposeStorageContext = createContext<ComposeStorage | null>(null);
