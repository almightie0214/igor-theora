import { expect, it } from 'vitest';
import { ability, applyRole, modelPayload, roleOptions, splitKey, users } from './model';
import type { Catalog } from './model';
import { catalog, entry, initial } from './test-helpers';

it.each([
  { name: 'provider wins', live: { provider_tokens: 200, reasoning_efforts: ['none', 'max'] }, status: true, window: 200, efforts: ['none', 'max'], editable: [false, false], configured: [false, false] },
  { name: 'table window is not provider metadata', live: { context_tokens: 999 }, status: true, window: 123, efforts: ['high'], editable: [true, true], configured: [true, true] },
  { name: 'provider lookup failure retains all saved metadata', live: { provider_tokens: 200, reasoning_efforts: ['low'] }, status: false, window: 123, efforts: ['high'], editable: [true, true], configured: [true, true] },
  { name: 'item lookup failure retains saved metadata', live: { provider_tokens: 200, reasoning_efforts: [], capability_lookup_failed: true }, status: true, window: 123, efforts: ['high'], editable: [true, true], configured: [true, true] },
  { name: 'confirmed unsupported is distinct from unknown', live: { reasoning_efforts: [] }, status: true, window: 123, efforts: [], editable: [true, false], configured: [true, false] },
  { name: 'provider without window or strengths marks both stored values', live: { provider_tokens: 0, reasoning_efforts: null }, status: true, window: 123, efforts: ['high'], editable: [true, true], configured: [true, true] },
  { name: 'a zero window and an empty list keep only the list configured', live: {}, status: true, window: 0, efforts: [], editable: [true, true], configured: [false, true],
    saved: { id: 'm', context_tokens: 0, reasoning_efforts: [] } },
])('$name', ({ live, status, window, efforts, editable, configured, saved: stored }) => {
  const saved = { codex: [stored ?? { id: 'm', context_tokens: 123, reasoning_efforts: ['high'], service_tiers: [{ id: 'priority' }] }] };
  const models = { codex: [{ id: 'm', ...live }], status: { codex: { ok: status } } } as Catalog;
  const result = ability(models, saved, 'codex:m');
  expect(result.context_tokens).toBe(window); expect(result.reasoning_efforts).toEqual(efforts);
  expect([result.windowPart, result.effortPart]).toEqual(editable);
  expect([result.windowConfigured, result.effortsConfigured]).toEqual(configured);
  expect(modelPayload(models, saved, ['codex:m']).capabilities['codex:m']).toEqual({ context_tokens: window, reasoning_efforts: efforts,
    service_tiers: result.given ? null : [{ id: 'priority' }] });
});
it('keeps configured unlisted choices, connected CLI and explicit shown filtering without parsing colons twice', () => {
  const providers = [{ id: 'codex', name: 'Codex', connected: true }, { id: 'claudecode', name: 'CLI', connected: true, cli: true }, { id: 'agy', name: 'offline', connected: false }] as const;
  const groups = roleOptions(providers, catalog(), { implementer: [entry('missing:variant')] }, ['codex:unknown', 'claudecode:manual']);
  expect(groups.map(group => [group.provider.id, group.items.map(item => item.id)])).toEqual([
    ['codex', ['missing:variant', 'unknown']], ['claudecode', ['manual']],
  ]);
  expect(splitKey('codex:missing:variant')).toEqual({ provider: 'codex', model: 'missing:variant' });
  expect(users({ reviewer: [entry(), entry()], implementer: [entry()] }, 'codex:sol')).toBe('구현자 1 · 검토자 2');
});
it('propagates inherited role previews without mutating the saved snapshot or an explicitly edited child', () => {
  const data = initial(); data.roles_inherited = { retro: 'reviewer', librarian: 'retro' };
  const first = applyRole(data, { role: 'reviewer', entries: [entry('next')] });
  expect(first.roles?.librarian[0].model).toBe('next'); expect(data.roles?.reviewer[0].model).toBe('retired');
  const child = applyRole(first, { role: 'retro', entries: [entry('own')] });
  const changed = applyRole(child, { role: 'reviewer', entries: [entry('later')] });
  expect(changed.roles?.retro[0].model).toBe('own'); expect(changed.roles?.librarian[0].model).toBe('own');
});
