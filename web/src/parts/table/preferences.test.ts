import { expect, it } from 'vitest';
import { TablePreferences } from './preferences';
import type { WidthConfig } from './widths';

const config: WidthConfig = { widthKey: 'shared', room: 'title', saved: ['id', 'amount'], columns: [
  { id: 'id', label: 'ID', minWidth: 64 }, { id: 'title', label: '제목', minWidth: 100 },
  { id: 'amount', label: '값', minWidth: 60 },
] };
it('shares saved widths between views, preserves absent columns, and keeps page configurations separate', () => {
  const data = new Map<string, string>();
  const storage = { getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => { data.set(key, value); } };
  const preferences = new TablePreferences(storage);
  const alternate = { ...config, columns: [...config.columns.slice(0, 2), { id: 'status', label: '상태', minWidth: 80 }], saved: ['id', 'status'] };
  const page = { ...config, memory: 'page' as const };
  const pageAlternate = { ...alternate, memory: 'page' as const };
  preferences.get(config); preferences.get(alternate); preferences.get(page); preferences.get(pageAlternate);
  preferences.setWidths(config, { id: 200, title: 600, amount: 120 });
  preferences.setWidths(alternate, { id: 220, title: 400, status: 150 });
  expect(preferences.get(config).widths).toEqual({ id: 220, title: 600, amount: 120 });
  expect(preferences.get(page).widths).toEqual({});
  expect(new TablePreferences(storage).get(config).widths).toEqual({ id: 220, amount: 120 });
  preferences.setWidths(page, { id: 180, title: 300, amount: 110 });
  expect(preferences.get(pageAlternate).widths).toEqual({});
  expect(preferences.get(alternate).widths.id).toBe(220);
});
it('retains valid page values after storage write failure and keeps orders page-only until reset', () => {
  const preferences = new TablePreferences({ getItem: () => null, setItem() { throw Error('blocked'); } });
  preferences.setWidths(config, { id: 150, title: 500, amount: 90 });
  preferences.setOrder(config, { column: 'id', direction: 'ascending' });
  expect(preferences.get(config).widths.id).toBe(150);
  expect(preferences.get(config).order?.column).toBe('id');
  preferences.resetOrders();
  expect(preferences.get(config).order).toBeUndefined();
  expect(preferences.get(config).widths.id).toBe(150);
});
