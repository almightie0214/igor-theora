import { expect, it } from 'vitest';
import { hexOf, hsvOf, sampledColor } from './colors';

it.each([
  ['#000000', 0, 0, 0], ['#ffffff', 0, 0, 1], ['#808080', 0, 0, 128 / 255],
  ['#ff0000', 0, 1, 1], ['#ffff00', 60, 1, 1], ['#00ff00', 120, 1, 1],
  ['#00ffff', 180, 1, 1], ['#0000ff', 240, 1, 1], ['#ff00ff', 300, 1, 1],
  ['#804020', 20, .75, 128 / 255],
] as const)('converts palette %s to HSV and back', (hex, h, s, v) => {
  const hsv = hsvOf(hex);
  expect(hsv.h).toBeCloseTo(h);
  expect(hsv.s).toBeCloseTo(s);
  expect(hsv.v).toBeCloseTo(v);
  expect(hexOf(hsv)).toBe(hex);
});
it.each([
  [360, 1, 1, '#ff0000'], [180, .5, .5, '#408080'], [0, 0, .5, '#808080'],
] as const)('converts edited HSV %s %s %s', (h, s, v, hex) => {
  expect(hexOf({ h, s, v })).toBe(hex);
});
it.each([
  ['rgb(255, 128, 0)', '#ff8000'], ['rgb(0 255 0 / 1)', '#00ff00'],
  ['rgba(255, 0, 0, 0.25)', 'color-mix(in srgb, #ff0000 25%, transparent)'],
  ['color(srgb 0.5 0 1 / 0.5)', 'color-mix(in srgb, #8000ff 50%, transparent)'],
  ['rgba(300, -1, 128, 2)', '#ff0080'],
  ['rgba(0, 0, 255, -1)', 'color-mix(in srgb, #0000ff 0%, transparent)'],
  ['color(display-p3 1 0 0)', null], ['rgb(NaN 0 0)', null], ['rgb(1 2)', null],
  ['rgb(1 2 3 4 5)', null], ['#ffffff', null], ['', null],
])('imports computed color %s without discarding alpha', (input, expected) => {
  expect(sampledColor(input!)).toBe(expected);
});
