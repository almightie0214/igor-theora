import { expect, it } from 'vitest';
import { fitWidths, readWidths, resizeRange, resizeWidths, sumWidths } from './widths';
import type { WidthConfig } from './widths';

const config: WidthConfig = {
  widthKey: 'example', room: 'title', saved: ['id', 'meta'],
  columns: [{ id: 'id', label: 'ID', minWidth: 64, width: 120 },
    { id: 'title', label: '제목', minWidth: 100 }, { id: 'meta', label: '값', minWidth: 60, width: 100 }],
};
it.each([
  ['null', {}], ['[]', {}], ['{broken', {}], ['{"id":60,"meta":"100"}', {}],
  ['{"id":2000,"meta":100,"title":300,"unknown":200}', { id: 2000, meta: 100 }],
])('reads only valid persisted columns: %s', (data, expected) => {
  expect(readWidths(config, { getItem: () => data, setItem() {} })).toEqual(expected);
});
it('ignores unavailable storage', () => {
  expect(readWidths(config, { getItem() { throw Error('blocked'); }, setItem() {} })).toEqual({});
});
it('fits content with a cap, protects headers without a cap, and shrinks only unsaved spare', () => {
  const values = fitWidths(config, 1000, {}, { id: 80.2, meta: 1000 });
  expect(values).toEqual({ id: 81, meta: 320, title: 599 });
  const capped: WidthConfig = {
    ...config,
    columns: [
      { id: 'id', label: 'ID', minWidth: 64, width: 120, maxWidth: 140 },
      { id: 'title', label: '제목', minWidth: 100 },
      { id: 'meta', label: '값', minWidth: 60, width: 100 },
    ],
  };
  expect(fitWidths(capped, 1000, {}, { id: 300, meta: 1000 })).toEqual({ id: 140, meta: 320, title: 540 });
  expect(fitWidths(capped, 1000, {}, { id: 300 }, { id: 180 }).id).toBe(180);
  expect(fitWidths({
    ...capped,
    columns: [{ id: 'id', label: 'ID', minWidth: 160, width: 120, maxWidth: 140 }, capped.columns[1], capped.columns[2]],
  }, 1000, {}, { id: 300 }).id).toBe(160);
  expect(fitWidths(capped, 1000, { id: 240 }, { id: 300 }).id).toBe(240);
  expect(resizeRange(capped, { id: 140, title: 400, meta: 100 }, 'id', 640).end).toBe(440);
  expect(resizeWidths(capped, { id: 140, title: 400, meta: 100 }, 'id', 260, 640)).toEqual({ id: 260, title: 280, meta: 100 });
  const narrow = fitWidths(config, 250, {}, { id: 300, meta: 80 });
  expect(sumWidths(narrow)).toBeCloseTo(250);
  expect(narrow.id).toBeGreaterThanOrEqual(64);
  expect(narrow.meta).toBeGreaterThanOrEqual(60);
  expect(fitWidths(config, 10)).toEqual({ id: 64, meta: 60, title: 100 });
  expect(fitWidths(config, 100, {}, { id: 300 }, { id: 2000 }).id).toBe(2000);
  expect(fitWidths(config, 100, { id: 90 }, {}, { id: 2000 }).id).toBe(90);
  expect(fitWidths(config, 100, { id: 2000 }).id).toBe(2000);
});
it('absorbs into the room to the right, then the next column, then overflows without losing user widths', () => {
  const before = { id: 120, title: 300, meta: 100 };
  const changed = resizeWidths(config, before, 'id', 170, 520);
  expect(changed).toEqual({ id: 170, title: 250, meta: 100 });
  const roomChange = resizeWidths(config, before, 'title', 330, 520);
  expect(roomChange).toEqual({ id: 120, title: 330, meta: 70 });
  const overflow = resizeWidths(config, before, 'id', 500, 520);
  expect(overflow).toEqual({ id: 500, title: 100, meta: 100 });
  const reverse = resizeWidths(config, overflow, 'id', 490, 520);
  expect(reverse).toEqual({ id: 490, title: 100, meta: 100 });
  expect(resizeWidths(config, reverse, 'id', 20, 520).id).toBe(64);
  expect(resizeRange(config, before, 'id', 520).end).toBe(320);
});
it('preserves a paired header floor and consumes existing overflow before regrowing it', () => {
  const before = { id: 250, title: 200, meta: 100 };
  expect(resizeWidths(config, before, 'id', 300, 400, { title: 180 })).toEqual({ id: 300, title: 180, meta: 100 });
  expect(resizeWidths(config, before, 'id', 200, 400)).toEqual({ id: 200, title: 200, meta: 100 });
});
