import { expect, it } from 'vitest';
import { actions, normalizeSequence, sampleStroke, startStroke, validatePreferences } from './recognition';
import { GesturePreferences } from './preferences';

it.each([[' ↓ d →r  ↑u ← l ', 'DRUL'], ['ll rrr', 'LR'], ['↑ ↓', 'UD']])('normalizes %s without merging distinct turns', (input, expected) => {
  expect(normalizeSequence(input)).toBe(expected);
});
it('samples jitter, threshold, repeated directions, exact diagonals and a final release turn identically', () => {
  const stroke = startStroke({ clientX: 100, clientY: 100 });
  const samples: [number, number, string][] = [[102, 103, ''], [106, 100, 'R'], [112, 100, 'R'], [132, 120, 'R'], [112, 120, 'RD'], [92, 120, 'RDL']];
  for (const [clientX, clientY, expected] of samples) {
    sampleStroke(stroke, { clientX, clientY }); expect(stroke.sequence).toBe(expected);
  }
  expect(stroke.points).toEqual([{ x: 100, y: 100 }, ...samples.map(([x, y]) => ({ x, y }))]);
  sampleStroke(stroke, { clientX: 92, clientY: 120 }); expect(stroke.points).toHaveLength(7);
});
it.each([
  null, [], { enabled: 'false', bindings: [] }, { enabled: false, bindings: {} }, { enabled: false, bindings: [null] },
  ...[1, '', 'LX'].map(sequence => ({ enabled: false, bindings: [{ sequence, action: 'back' }] })),
  { enabled: false, bindings: [{ sequence: 'U', action: 'run' }] },
  { enabled: true, bindings: [{ sequence: 'L', action: 'back' }, { sequence: '← l', action: 'top' }] },
])('rejects invalid snapshots atomically: %j', input => {
  const preferences = new GesturePreferences(false, () => ({ getItem: () => null, setItem: () => { throw new Error('must not write'); } }));
  const before = preferences.read();
  expect(() => preferences.apply(input)).toThrow(TypeError); expect(preferences.read()).toEqual(before);
  expect(preferences.getSnapshot().pending).toBe(false);
});
it('validates all actions, prefixes and empty preferences without implicitly adding defaults', () => {
  const value = { enabled: false, bindings: actions.map((action, i) => ({ sequence: 'LR'.repeat(i + 1), action })) };
  expect(validatePreferences(value)).toEqual(value);
  expect(validatePreferences({ enabled: true, bindings: [] })).toEqual({ enabled: true, bindings: [] });
});
it('separates environment keys, preserves detached memory and autosaves only confirmed latest values', async () => {
  const values = new Map<string, string>();
  const storage = { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value); } };
  const browser = new GesturePreferences(false, () => storage), app = new GesturePreferences(true, () => storage);
  expect(browser.read().enabled).toBe(true); expect(browser.read().bindings).toHaveLength(4); expect(values.size).toBe(0);
  const value = { enabled: false, bindings: [{ sequence: '↓ d →r', action: 'usage' }] };
  browser.apply(value); value.bindings[0].sequence = 'U';
  const detached = browser.read(); detached.enabled = true; detached.bindings.length = 0;
  expect(browser.read()).toEqual({ enabled: false, bindings: [{ sequence: 'DR', action: 'usage' }] }); expect(values.size).toBe(0);
  await new Promise<void>(resolve => { const stop = browser.subscribe(() => { if (!browser.getSnapshot().pending) { stop(); resolve(); } }); });
  expect(new GesturePreferences(false, () => storage).read()).toEqual(browser.read());
  expect(app.read().enabled).toBe(true);
  app.apply({ enabled: true, bindings: [] }); await app.flush();
  expect(new GesturePreferences(true, () => storage).read().bindings).toEqual([]);
  expect(new GesturePreferences(false, () => storage).read().enabled).toBe(false);
});
it.each(['{', JSON.stringify({ enabled: false, bindings: [{ sequence: 'U', action: 'delete' }] }), 'access', 'read'])('reports bad storage %s without overwriting on read', saved => {
  let writes = 0;
  const preferences = new GesturePreferences(false, () => {
    if (saved === 'access') throw new Error('access denied');
    return { getItem: () => { if (saved === 'read') throw new Error('read denied'); return saved; }, setItem: () => { writes++; } };
  });
  expect(preferences.getSnapshot().readError).toBe(true); expect(preferences.read().enabled).toBe(true); expect(writes).toBe(0);
});
it('retains OFF and valid mappings on failed persistence and retries the latest state', async () => {
  let denied = true, saved: string | null = null;
  const preferences = new GesturePreferences(false, () => ({ getItem: () => saved, setItem: (_, value) => {
    if (denied) throw new Error('write denied'); saved = value;
  } }));
  preferences.apply({ enabled: false, bindings: [{ sequence: 'D', action: 'back' }] }); await preferences.flush();
  expect(preferences.read().enabled).toBe(false); expect(preferences.dirty()).toBe(true); expect(saved).toBe(null);
  preferences.apply({ enabled: false, bindings: [] }); denied = false; preferences.save();
  expect(JSON.parse(saved!)).toEqual({ enabled: false, bindings: [] }); expect(preferences.dirty()).toBe(false);
});
