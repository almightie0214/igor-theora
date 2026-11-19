import { expect, it } from 'vitest';
import { calculate, card, elkInput, geometry, loadELK, validate } from './layout';
import type { ElkConstructor, ElkLoader, Geometry, Topology } from './layout';

const input: Topology = { nodes: [{ id: 'a' }, { id: 'b' }, { id: 'c' }], edges: [
  { id: 'ab', source: 'a', target: 'b', wait: false }, { id: 'ac', source: 'a', target: 'c', wait: false },
] };
it('ports split fanouts and real ELK returns orthogonal central ports without entering cards', async () => {
  expect(elkInput(input, false).edges?.[0].targets).toEqual(['b:in']);
  expect(elkInput(input, true).edges?.[0].targets).toEqual(['b:in:a']);
  const layout = await calculate(input);
  expect(Object.keys(layout.positions)).toEqual(['a', 'b', 'c']);
  expect(layout.routes).toHaveLength(2);
  expect(validate(layout)).toBe(layout);
  expect(layout.width).toBeGreaterThan(card.width);
});
it('rejects missing sections, wrong arrow approach, nonorthogonal edges, card intersections and unrelated overlap', () => {
  expect(() => geometry({ id: 'root', edges: [] }, input.edges)).toThrow('ELK edge has no single section');
  const layout: Geometry = { width: 500, height: 120, positions: { a: { x: 0, y: 0 }, b: { x: 260, y: 0 } },
    routes: [{ ...input.edges[0], points: [[200, 48], [260, 48]] }] };
  expect(validate(layout)).toBe(layout);
  const cases: [Geometry, string][] = [
    [{ ...layout, routes: [{ ...layout.routes[0], points: [[200, 48], [257, 48], [260, 48]] }] }, 'arrow approach'],
    [{ ...layout, routes: [{ ...layout.routes[0], points: [[200, 48], [220, 60], [240, 48], [260, 48]] }] }, 'not orthogonal'],
    [{ ...layout, positions: { ...layout.positions, mid: { x: 210, y: 0 } } }, 'enters a card'],
    [{ ...layout, positions: { ...layout.positions, c: { x: 0, y: 0 }, d: { x: 260, y: 0 } },
      routes: [...layout.routes, { id: 'cd', source: 'c', target: 'd', wait: false, points: [[200, 48], [260, 48]] }] }, 'share a segment'],
  ];
  for (const [value, message] of cases) expect(() => validate(value)).toThrow(message);
});
it('shares concurrent lazy imports and releases failed imports for retry', async () => {
  let attempts = 0;
  const loader: ElkLoader = async () => {
    if (++attempts === 1) throw new Error('unavailable');
    return class { async layout() { return { id: 'root' }; } } satisfies ElkConstructor;
  };
  await expect(Promise.all([loadELK(loader), loadELK(loader)])).rejects.toThrow('unavailable');
  expect(attempts).toBe(1);
  const [first, second] = await Promise.all([loadELK(loader), loadELK(loader)]);
  expect(first).toBe(second); expect(attempts).toBe(2);
});
