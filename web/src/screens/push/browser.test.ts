import { afterEach, expect, it } from 'vitest';
import { browserPush } from './browser';
import { deferred } from '../../data/test-helpers';

const restores: (() => void)[] = [];
function replace(target: object, key: string, value: unknown) {
  const before = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { configurable: true, value });
  restores.push(() => { if (before) Object.defineProperty(target, key, before); else Reflect.deleteProperty(target, key); });
}
afterEach(() => { restores.splice(0).reverse().forEach(restore => restore()); });

it.each([
  { userAgent: 'iPhone', platform: 'iPhone', touch: 1 },
  { userAgent: 'Safari', platform: 'MacIntel', touch: 5 },
])('requires home-screen installation on $platform', ({ userAgent, platform, touch }) => {
  replace(navigator, 'userAgent', userAgent); replace(navigator, 'platform', platform); replace(navigator, 'maxTouchPoints', touch);
  replace(navigator, 'standalone', false);
  expect(browserPush.unavailable()).toBe('install');
  replace(navigator, 'standalone', true);
  expect(browserPush.unavailable()).not.toBe('install');
});

it('registers the unchanged root worker and waits for its ready push manager', async () => {
  const ready = deferred<{ pushManager: object }>();
  const registrations: { path: string; options: RegistrationOptions }[] = [];
  replace(navigator, 'serviceWorker', {
    register: async (path: string, options: RegistrationOptions) => { registrations.push({ path, options }); },
    ready: ready.promise,
  });
  let resolved = false;
  const manager = browserPush.manager().then(value => { resolved = true; return value; });
  await Promise.resolve();
  expect(registrations).toEqual([{ path: '/push-worker.js', options: { scope: '/' } }]);
  expect(resolved).toBe(false);
  const pushManager = {}; ready.resolve({ pushManager });
  expect(await manager).toBe(pushManager);
});

it('accepts installed display mode and checks missing browser features', () => {
  replace(navigator, 'userAgent', 'iPad'); replace(navigator, 'standalone', false);
  replace(window, 'matchMedia', () => ({ matches: true }));
  const features = [[navigator, 'serviceWorker'], [window, 'PushManager'], [window, 'Notification'], [window, 'indexedDB']] as const;
  features.forEach(([target, key]) => replace(target, key, {}));
  expect(browserPush.unavailable()).toBeUndefined();
  for (const [target, key] of features) {
    Reflect.deleteProperty(target, key);
    let owner = Object.getPrototypeOf(target);
    while (owner && key in target) {
      const descriptor = Object.getOwnPropertyDescriptor(owner, key);
      if (descriptor) {
        const original = owner;
        Reflect.deleteProperty(original, key);
        restores.push(() => Object.defineProperty(original, key, descriptor));
      }
      owner = Object.getPrototypeOf(owner);
    }
    expect(browserPush.unavailable()).toBe('unsupported');
    replace(target, key, {});
  }
});
