import { describe, expect, it } from 'vitest';
import { ApiClient, projectPath } from './api';
import { ApiError, ErrorStore } from './errors';
import { Requests, deferred } from './test-helpers';

describe('API client', () => {
  it.each([[409, 'conflict'], [400, 'invalid'], [404, 'not-found'], [500, 'server']] as const)(
    'classifies %s for reads and writes without retries', async (status, kind) => {
      const requests = new Requests(), api = new ApiClient(requests.fetch);
      for (const send of [() => api.get('/api/task/g/t', { project: 'B' }), () => api.post('/execution', { action: 'start' }, { project: 'B' })]) {
        const promise = send();
        requests.calls.at(-1)!.reply({ error: 'reason', field: 'value' }, status);
        await expect(promise).rejects.toMatchObject({ kind, status, body: { error: 'reason', field: 'value' }, message: 'reason' });
      }
      expect(requests.calls).toHaveLength(2);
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
    const home = api.post('/settings/cache', { ttl: '1h' });
    requests.calls[1].reply({ revision: 'next' });
    await home;
    expect(requests.calls[1].path).toBe('/settings/cache');
    expect(requests.calls[1].init.keepalive).toBe(true);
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
});
