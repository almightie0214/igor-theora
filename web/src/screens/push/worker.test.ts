import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import vm from 'node:vm';
import { expect, it } from 'vitest';

const workerText = await readFile(resolve(import.meta.dirname, '../../../public/push-worker.js'), 'utf8');
const origin = 'https://pc.tail.ts.net';
const source = 'a'.repeat(64);
const payload = {
  url: `/design/17?source=${source}`,
  title: '대화 제목',
  body: '답 본문 앞부분',
  tag: `theora:chat:${source}:17`,
};

type NotificationOptions = {
  body?: string;
  tag?: string;
  renotify?: boolean;
  data?: { url?: unknown };
};
type ShownNotice = NotificationOptions & { title: string };
type PushData = { json: () => unknown } | undefined;
type WindowClient = {
  url: string;
  focused: boolean;
  visibilityState: string;
  focus: () => Promise<WindowClient | null>;
  postMessage: (message: unknown) => void;
  navigate: () => never;
};
type WorkerEvent = {
  data?: PushData;
  notification?: { data?: unknown; close: () => void };
  waitUntil: (promise: Promise<unknown>) => void;
};

function makeData(value: unknown): PushData {
  return { json: () => JSON.parse(JSON.stringify(value)) as unknown };
}

function createWorker(
  show: (title: string, options?: NotificationOptions) => Promise<void> = async () => {},
  windows: WindowClient[] = [],
) {
  const handlers: Record<string, (event: WorkerEvent) => void> = {};
  const opened: string[] = [];
  const self = {
    location: { origin },
    registration: { showNotification: show },
    clients: {
      matchAll: async (options: unknown) => {
        expect(structuredClone(options)).toEqual({ type: 'window', includeUncontrolled: true });
        return windows;
      },
      openWindow: async (path: string) => { opened.push(path); },
    },
    addEventListener: (name: string, fn: (event: WorkerEvent) => void) => { handlers[name] = fn; },
  };
  // No fetch, timers, or cache are provided in the worker context.
  vm.runInNewContext(workerText, { self, URL, Promise, console });

  function dispatch(type: 'push' | 'notificationclick', event: Omit<WorkerEvent, 'waitUntil'>): Promise<unknown> {
    let settled: Promise<unknown> | undefined;
    handlers[type]({ ...event, waitUntil: promise => { settled = promise; } });
    expect(typeof settled?.then).toBe('function');
    return settled!;
  }

  return {
    opened,
    push: (data: PushData) => dispatch('push', { data }),
    click: (data: unknown) => {
      let closed = false;
      const job = dispatch('notificationclick', {
        notification: { data, close: () => { closed = true; } },
      });
      expect(closed).toBe(true);
      return job;
    },
  };
}

function makeClient(name: string, log: unknown[], options: Partial<WindowClient> = {}): WindowClient {
  return {
    url: `${origin}/tasks`,
    focused: false,
    visibilityState: 'hidden',
    async focus() {
      log.push(`${name}:focus`);
      return this;
    },
    postMessage(message: unknown) {
      log.push([name, structuredClone(message)]);
    },
    navigate() {
      throw new Error('페이지를 다시 부르면 안 된다');
    },
    ...options,
  };
}

it('serializes push notifications and shows valid chat payloads with renotify', async () => {
  const shown: ShownNotice[] = [];
  let releaseShow!: () => void;
  let hold = true;
  const worker = createWorker(async (title, options) => {
    shown.push(structuredClone({ title, ...options }));
    if (hold) await new Promise<void>(resolve => { releaseShow = resolve; });
  });

  const first = worker.push(makeData(payload));
  await new Promise(resolve => setImmediate(resolve));
  const second = worker.push(makeData({
    ...payload,
    url: `/design/18?source=${source}`,
    tag: `theora:chat:${source}:18`,
  }));
  await new Promise(resolve => setImmediate(resolve));
  expect(shown).toHaveLength(1);

  hold = false;
  releaseShow();
  await first;
  await second;
  expect(shown[0]).toEqual({
    title: payload.title,
    body: payload.body,
    tag: payload.tag,
    renotify: true,
    data: { url: payload.url },
  });
  expect(shown[1].tag).toBe(`theora:chat:${source}:18`);
  expect(shown[1].data).toEqual({ url: `/design/18?source=${source}` });

  await worker.push(makeData({ ...payload, body: '새 답' }));
  expect(shown.at(-1)?.tag).toBe(shown[0].tag);
  expect(shown.at(-1)?.body).toBe('새 답');
});

it('falls back to a general notification on invalid or mismatched push payloads', async () => {
  const shown: ShownNotice[] = [];
  const worker = createWorker(async (title, options) => {
    shown.push(structuredClone({ title, ...options }));
  });
  const invalid: PushData[] = [
    undefined,
    { json() { throw new SyntaxError('not JSON'); } },
    makeData(null),
    makeData([]),
    makeData({}),
    ...['/design/0', '/design/017', `${origin}/design/17`, `${payload.url}&x=1`, `${payload.url}\n`, payload.url.replace(source, 'A'.repeat(64))]
      .map(url => makeData({ ...payload, url })),
    makeData({ ...payload, tag: `theora:chat:${source}:18` }),
    makeData({ ...payload, tag: `theora:chat:${'b'.repeat(64)}:17` }),
    makeData({ ...payload, title: 17 }),
    makeData({ ...payload, body: null }),
  ];

  for (const input of invalid) {
    await worker.push(input);
    expect(shown.at(-1)).toEqual({
      title: 'Theora',
      body: 'Theora에 새 알림이 있습니다',
      data: { url: '/design' },
      tag: 'theora:general',
    });
  }
});

it('recovers the push queue after a showNotification failure', async () => {
  const shown: ShownNotice[] = [];
  let failShow = true;
  const worker = createWorker(async (title, options) => {
    if (failShow) throw new Error('notification failed');
    shown.push(structuredClone({ title, ...options }));
  });

  await expect(worker.push(makeData(payload))).rejects.toThrow(/notification failed/);
  failShow = false;
  await worker.push(makeData(payload));
  expect(shown).toHaveLength(1);
  expect(shown[0].tag).toBe(payload.tag);
});

it.each(['focused', 'visible', 'first'] as const)(
  'selects same-origin window by %s priority on notificationclick without navigating',
  async preferred => {
    const log: unknown[] = [];
    const windows = [
      makeClient('foreign', log, { url: 'https://elsewhere.invalid/tasks', focused: true }),
      makeClient('malformed', log, { url: '://invalid-url', focused: true }),
      makeClient('first', log),
      makeClient('visible', log, { visibilityState: preferred === 'first' ? 'hidden' : 'visible' }),
      makeClient('focused', log, { focused: preferred === 'focused' }),
    ];
    const worker = createWorker(undefined, windows);
    await worker.click({ url: payload.url });
    expect(log).toEqual([`${preferred}:focus`, [preferred, { type: 'theora-open', url: payload.url }]]);
    expect(worker.opened).toEqual([]);
  },
);

it('falls back to openWindow when focus fails or no window exists and normalizes click URLs', async () => {
  for (const focus of [async () => { throw new Error('focus denied'); }, async () => null]) {
    const log: unknown[] = [];
    const failed = createWorker(undefined, [makeClient('failed', log, { focus }), makeClient('other', log)]);
    await failed.click({ url: payload.url });
    expect(failed.opened).toEqual([payload.url]);
    expect(log).toEqual([]);
  }

  const empty = createWorker();
  await empty.click({ url: payload.url });
  expect(empty.opened).toEqual([payload.url]);

  for (const target of [undefined, {}, { url: origin + payload.url }, { url: '/settings' }, { url: `${payload.url}\n` }, { url: 17 }, { url: '/design' }]) {
    const fallback = createWorker();
    await fallback.click(target);
    expect(fallback.opened).toEqual(['/design']);
  }

  const genericLog: unknown[] = [];
  const generic = createWorker(undefined, [makeClient('generic', genericLog)]);
  await generic.click({ url: '/design' });
  expect(genericLog).toEqual(['generic:focus', ['generic', { type: 'theora-open', url: '/design' }]]);
  expect(generic.opened).toEqual([]);
});
