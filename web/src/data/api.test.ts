import { describe, expect, it } from 'vitest';
import { ApiClient, projectPath } from './api';
import { ApiError, ErrorStore } from './errors';
import { Requests, deferred } from './test-helpers';

describe('API client', () => {
  it.each([[409, 'conflict'], [400, 'invalid'], [404, 'not-found'], [500, 'server']] as const)(
    'classifies %s for reads and writes without retries', async (status, kind) => {
      const requests = new Requests(), api = new ApiClient(requests.fetch);
      for (const send of [() => api.get('/api/task/g/t', { project: 'B' }),
        () => api.getArrayBuffer('/api/design/attachment/1', { project: 'B' }),
        () => api.post('/execution', { action: 'start' }, { project: 'B' }),
        () => api.post('/settings/assistant/avatar', {}, { raw: { body: new Blob(['PNG']), contentType: 'image/png' } })]) {
        const promise = send();
        requests.calls.at(-1)!.reply({ error: 'reason', field: 'value' }, status);
        await expect(promise).rejects.toMatchObject({ kind, status, body: { error: 'reason', field: 'value' }, message: 'reason' });
      }
      expect(requests.calls).toHaveLength(4);
    },
  );
  it('uses explicit request sources, preserves queries, and never refreshes after a write', async () => {
    const requests = new Requests(), api = new ApiClient(requests.fetch);
    expect(projectPath('/api/log/g/t?after=7&project=A', 'B & C')).toBe('/api/log/g/t?after=7&project=B+%26+C');
    const a = api.post('/task/tell', { text: 'hello' }, { project: 'B', form: true });
    requests.calls[0].reply({ accepted: true });
    await expect(a).resolves.toEqual({ accepted: true, status: 200 });
    expect(requests.calls[0].path).toBe('/task/tell?project=B');
    expect(String(requests.calls[0].init.body)).toBe('text=hello');
    expect(requests.calls[0].init.headers).toEqual({ 'Content-Type': 'application/x-www-form-urlencoded' });
    const home = api.post('/settings/limits', { max_parallel_tasks: 4 });
    requests.calls[1].reply({ revision: 'next' });
    await home;
    expect(requests.calls[1].path).toBe('/settings/limits');
    expect(requests.calls[1].init.keepalive).toBe(true);
    expect(requests.calls[1].init.body).toBe('{"max_parallel_tasks":4}');
    expect(requests.calls[1].init.headers).toEqual({ 'Content-Type': 'application/json' });
    expect(requests.calls).toHaveLength(2);
  });
  it('cancels locally even when fetch/body ignores abort, but does not cancel writes on navigation', async () => {
    const body = deferred<string>(), requests = new Requests();
    const api = new ApiClient(async () => ({ ok: true, status: 200, text: () => body.promise }) as Response);
    const read = api.get('/private');
    const cancelled = expect(read).rejects.toMatchObject({ kind: 'cancelled' });
    api.setAddress('/next');
    await cancelled;
    body.resolve('{}');
    const writer = new ApiClient(requests.fetch), write = writer.post('/task/tell', {});
    writer.setAddress('/elsewhere');
    requests.calls[0].reply({ accepted: true });
    await expect(write).resolves.toMatchObject({ accepted: true });
    const controller = new AbortController(); controller.abort();
    await expect(writer.get('/never', { signal: controller.signal })).rejects.toMatchObject({ kind: 'cancelled' });
    expect(requests.calls).toHaveLength(1);
  });
  it('returns safe JSON diagnostics, text reads, non-JSON errors and network failures', async () => {
    const api = new ApiClient(async () => new Response('{"secret":"sensitive" BROKEN}'));
    const error = await api.get<never>('/api/private?token=hidden').catch(error => error as ApiError);
    expect(error.kind).toBe('json');
    expect(error.message).not.toMatch(/sensitive|hidden/);
    const plain = new ApiClient(async () => new Response('plain text'));
    await expect(plain.getText('/log/g/t')).resolves.toBe('plain text');
    const failed = new ApiClient(async () => new Response('unavailable', { status: 500 }));
    await expect(failed.get('/api/projects')).rejects.toMatchObject({ kind: 'server', message: 'unavailable' });
    const network = new ApiClient(async () => { throw new TypeError('offline'); });
    await expect(network.get('/api/projects')).rejects.toMatchObject({ kind: 'network' });
  });
});

describe('raw API writes', () => {
  it('preserves PNG bytes above 64 KiB without keepalive and returns the normal response status', async () => {
    const requests = new Requests(), api = new ApiClient(requests.fetch);
    const bytes = new Uint8Array(70_000); bytes.set([137, 80, 78, 71, 0, 255]);
    const body = new Blob([bytes], { type: 'image/png' });
    const write = api.post('/settings/assistant/avatar', {}, { raw: { body, contentType: 'image/png' } });
    const call = requests.calls[0];
    expect(call.init.body).toBe(body);
    expect(new Uint8Array(await (call.init.body as Blob).arrayBuffer())).toEqual(bytes);
    expect(call.init.headers).toEqual({ 'Content-Type': 'image/png' });
    expect(call.init.keepalive).toBe(false);
    requests.calls[0].reply({ saved: true });
    await expect(write).resolves.toEqual({ saved: true, status: 200 });
    expect(requests.calls).toHaveLength(1);
  });
  it('reuses network failure and explicit cancellation handling for raw writes', async () => {
    const raw = { body: new Blob(['png']), contentType: 'image/png' };
    const offline = new ApiClient(async () => { throw new TypeError('offline'); });
    await expect(offline.post('/settings/assistant/avatar', {}, { raw })).rejects.toMatchObject({ kind: 'network', message: 'offline' });
    const requests = new Requests(), api = new ApiClient(requests.fetch), controller = new AbortController();
    const write = api.post('/settings/assistant/avatar', {}, { raw, signal: controller.signal });
    const cancelled = expect(write).rejects.toMatchObject({ kind: 'cancelled' });
    api.setAddress('/other');
    expect(requests.calls[0].init.signal?.aborted).toBe(false);
    controller.abort(); await cancelled;
    requests.calls[0].reply({ saved: true });
    expect(requests.calls).toHaveLength(1);
  });
});

describe('binary API reads', () => {
  it('preserves binary bytes, project path, identity and success error clearing', async () => {
    const calls: { path: string; init: RequestInit }[] = [];
    let failing = true;
    const bytes = new Uint8Array([0, 255, 128, 1]);
    const api = new ApiClient(async (path, init) => {
      calls.push({ path, init });
      return failing ? new Response('missing', { status: 404 }) : new Response(bytes);
    });
    const read = () => api.getArrayBuffer('/api/design/attachment/9', { project: 'A & B' });
    const error = await read().catch(error => error as ApiError);
    expect(error).toBeInstanceOf(ApiError);
    if (!(error instanceof ApiError)) throw new Error('expected ApiError');
    expect(error.request.path).toBe('/api/design/attachment/9?project=A+%26+B');
    expect(error.kind).toBe('not-found');
    expect(error.message).toBe('missing');
    api.errors.report(error);
    expect(api.errors.getSnapshot().area?.error).toBe(error);
    failing = false;
    expect(new Uint8Array(await read())).toEqual(bytes);
    expect(calls).toHaveLength(2);
    expect(calls[1].init.cache).toBe('no-store');
    expect(calls[1].path).toBe(error.request.path);
    expect(api.errors.getSnapshot().area).toBeNull();
  });
  it.each(['signal', 'address'] as const)('cancels binary body reads via %s even if the body ignores abort', async mode => {
    const body = deferred<ArrayBuffer>(), entered = deferred<void>();
    let signal: AbortSignal | null | undefined;
    const api = new ApiClient(async (_, init) => {
      signal = init.signal;
      return { ok: true, arrayBuffer: () => { entered.resolve(); return body.promise; } } as Response;
    });
    const controller = new AbortController();
    const read = api.getArrayBuffer('/api/design/attachment/9', { signal: controller.signal });
    const cancelled = expect(read).rejects.toMatchObject({ kind: 'cancelled', request: { path: '/api/design/attachment/9' } });
    await entered.promise;
    if (mode === 'signal') controller.abort(); else api.setAddress('/elsewhere');
    await cancelled;
    expect(signal?.aborted).toBe(true);
    body.resolve(new ArrayBuffer(2));
  });
});

describe('area error ordering', () => {
  it('keeps request/path ownership across delayed failure reports and other writers', () => {
    const errors = new ErrorStore();
    const a = errors.begin('/api/task?project=A'), b = errors.begin('/api/task?project=B');
    const fail = (request: typeof a, message = 'error') => new ApiError(message, 'server', request);
    errors.report(fail(a));
    const write = errors.begin();
    errors.report(fail(write, 'write'));
    errors.success(errors.begin(a.path));
    expect(errors.getSnapshot().area?.error.request).toBe(write);
    errors.report(fail(b, 'late B'));
    expect(errors.getSnapshot().area?.error.request).toBe(write);
    const late = errors.begin(a.path);
    errors.success(errors.begin(a.path));
    errors.report(fail(late));
    expect(errors.getSnapshot().area?.error.request).toBe(write);
    const latest = errors.begin(a.path); errors.report(fail(latest, 'new'));
    errors.success(a);
    expect(errors.getSnapshot().area?.error.request).toBe(latest);
    errors.success(errors.begin(a.path));
    expect(errors.getSnapshot().area).toBeNull();
  });
  it('suppresses inline/cancelled reports, resets areas on navigation, and deduplicates notices', () => {
    const errors = new ErrorStore(), old = new ApiError('old', 'server', errors.begin('/api'));
    errors.setAddress('/next'); errors.report(old);
    expect(errors.getSnapshot().area).toBeNull();
    errors.report(new ApiError('inline', 'invalid', errors.begin()), '', true);
    errors.report(new ApiError('abort', 'cancelled', errors.begin()));
    const warning = new ApiError('partial', 'server', errors.begin());
    errors.report(warning, 'partial'); errors.report(warning, 'partial');
    expect(errors.getSnapshot().area).toBeNull();
    expect(errors.getSnapshot().notices).toHaveLength(2);
    errors.dismiss(errors.getSnapshot().notices[0]);
    expect(errors.getSnapshot().notices).toHaveLength(1);
  });
  it('clears matching path notices on later success across address changes while keeping area address-scoped', () => {
    const errors = new ErrorStore();
    const fail = (request: ReturnType<ErrorStore['begin']>, message: string) => new ApiError(message, 'server', request);
    errors.setAddress('/tasks?q=needle');
    const searchFail = errors.begin('/api/project-search?q=needle');
    const otherFail = errors.begin('/api/other');
    const writeFail = errors.begin('POST /task/tell');
    const writeRetry = errors.begin('POST /task/tell');
    errors.report(fail(searchFail, 'search failed'), 'board-search');
    errors.report(fail(otherFail, 'other failed'), 'other');
    errors.report(fail(writeFail, 'write failed'), 'tell');
    expect(errors.getSnapshot().notices.map(item => item.key)).toEqual(['board-search', 'other', 'tell']);

    // Navigation clears area only; an in-flight write started before navigation still clears its notice on success.
    errors.setAddress('/tasks?view=goals&q=needle');
    expect(errors.getSnapshot().area).toBeNull();
    errors.success(writeRetry);
    expect(errors.getSnapshot().notices.map(item => item.key)).toEqual(['board-search', 'other']);

    // An older request cannot clear a newer failure; a later success for the same path clears across address changes.
    errors.success(searchFail);
    expect(errors.getSnapshot().notices.map(item => item.key)).toEqual(['board-search', 'other']);
    const searchRetry = errors.begin('/api/project-search?q=needle');
    errors.success(searchRetry);
    expect(errors.getSnapshot().notices.map(item => item.key)).toEqual(['other']);

    // Area recovery remains address-scoped even when a cross-address success clears the notice.
    errors.setAddress('/usage');
    const usageFail = errors.begin('/api/x');
    errors.report(fail(usageFail, 'usage failed'), 'usage-x');
    expect(errors.getSnapshot().area?.error.request).toBe(usageFail);
    errors.success({ id: usageFail.id + 1, address: '/tasks', path: '/api/x' });
    expect(errors.getSnapshot().notices.map(item => item.key)).toEqual(['other']);
    expect(errors.getSnapshot().area?.error.request).toBe(usageFail);
  });
});
