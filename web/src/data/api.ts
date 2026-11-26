import { t } from '../app/language';
import { ApiError, ErrorStore, jsonDiagnostic, statusKind } from './errors';
import type { RequestIdentity } from './errors';

export type Fetch = (path: string, init: RequestInit) => Promise<Response>;
export type RequestOptions = { project?: string; signal?: AbortSignal };
export type PostOptions = RequestOptions & ({ form?: boolean; raw?: never } | { raw: { body: BodyInit; contentType: string }; form?: never });
type ReadFormat = 'json' | 'text' | 'arrayBuffer';

export function projectPath(path: string, project?: string): string {
  if (!project) return path;
  const url = new URL(path, 'http://console.local');
  url.searchParams.set('project', project);
  return url.pathname + url.search + url.hash;
}

function responseMessage(body: unknown, status: number): string {
  if (typeof body === 'string') return body || String(status);
  if (body && typeof body === 'object') {
    for (const key of ['error', 'message']) {
      const value = (body as Record<string, unknown>)[key];
      if (typeof value === 'string' && value) return value;
    }
  }
  return String(status);
}

export class ApiClient {
  private reads = new Set<AbortController>();
  private address = '';
  constructor(private fetcher: Fetch = (path, init) => fetch(path, init), readonly errors = new ErrorStore()) {}

  setAddress(address: string) {
    if (address === this.address) return;
    this.address = address;
    this.errors.setAddress(address);
    this.reads.forEach(controller => controller.abort());
  }

  get<T>(path: string, options: RequestOptions = {}): Promise<T> {
    return this.read<T>(path, options, 'json');
  }
  getText(path: string, options: RequestOptions = {}): Promise<string> {
    return this.read<string>(path, options, 'text');
  }
  getArrayBuffer(path: string, options: RequestOptions = {}): Promise<ArrayBuffer> {
    return this.read<ArrayBuffer>(path, options, 'arrayBuffer');
  }
  private async read<T>(path: string, options: RequestOptions, format: ReadFormat): Promise<T> {
    path = projectPath(path, options.project);
    const request = this.errors.begin(path), controller = new AbortController();
    const abort = () => controller.abort();
    options.signal?.addEventListener('abort', abort, { once: true });
    if (options.signal?.aborted) abort();
    this.reads.add(controller);
    try {
      const data = await this.send<T>(path, { cache: 'no-store', signal: controller.signal }, request, format);
      this.errors.success(request);
      return data;
    } finally {
      options.signal?.removeEventListener('abort', abort);
      this.reads.delete(controller);
    }
  }

  async post<T extends object = Record<string, unknown>>(path: string, data: object, options: PostOptions = {}): Promise<T & { status: number }> {
    path = projectPath(path, options.project);
    const request = this.errors.begin('POST ' + path);
    const result = await this.send<T & { status: number }>(path, {
      method: 'POST', signal: options.signal, keepalive: !options.raw && path.startsWith('/settings/'),
      headers: { 'Content-Type': options.raw?.contentType ?? (options.form ? 'application/x-www-form-urlencoded' : 'application/json') },
      body: options.raw ? options.raw.body : options.form ? new URLSearchParams(data as Record<string, string>) : JSON.stringify(data),
    }, request, 'json');
    this.errors.success(request);
    return result;
  }

  private async send<T>(path: string, init: RequestInit, request: RequestIdentity, format: ReadFormat): Promise<T> {
    const signal = init.signal;
    const cancelled = () => new ApiError(t('요청 취소'), 'cancelled', request);
    if (signal?.aborted) throw cancelled();
    let abort: (() => void) | undefined;
    const stopped = new Promise<never>((_, reject) => {
      abort = () => reject(cancelled());
      signal?.addEventListener('abort', abort, { once: true });
    });
    try {
      return await Promise.race([this.response<T>(path, init, request, format), stopped]);
    } catch (error) {
      if (signal?.aborted) throw cancelled();
      if (error instanceof ApiError) throw error;
      throw new ApiError(error instanceof Error ? error.message : String(error), 'network', request);
    } finally {
      if (abort) signal?.removeEventListener('abort', abort);
    }
  }

  private async response<T>(path: string, init: RequestInit, request: RequestIdentity, format: ReadFormat): Promise<T> {
    const response = await this.fetcher(path, init);
    if (response.ok && format === 'arrayBuffer') return await response.arrayBuffer() as T;
    const raw = await response.text();
    let body: unknown = raw;
    if (format === 'json' || !response.ok) {
      try { body = JSON.parse(raw); }
      catch (error) {
        if (response.ok && init.method !== 'POST') {
          throw new ApiError(`JSON · GET ${path.split('?')[0]} · ${jsonDiagnostic(error)}`, 'json', request, response.status);
        }
      }
    }
    if (!response.ok) throw new ApiError(responseMessage(body, response.status), statusKind(response.status), request, response.status, body);
    if (init.method === 'POST') {
      const value = typeof body === 'object' && body !== null ? body : { message: body };
      return { ...value, status: response.status } as T;
    }
    return body as T;
  }
}
