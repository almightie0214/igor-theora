// maxWidth caps only initial auto-fit from measured content (default 320); headers, saved widths, and manual resize are uncapped.
export type WidthColumn = { id: string; label: string; minWidth: number; width?: number; maxWidth?: number };
export type WidthConfig = {
  widthKey: string;
  columns: readonly WidthColumn[];
  room: string;
  saved: readonly string[];
  memory?: 'local' | 'page';
};
export type Widths = Record<string, number>;
export type WidthStorage = Pick<Storage, 'getItem' | 'setItem'>;
export const storageKey = (config: WidthConfig) => `theora.table.${config.widthKey}`;
export const configurationKey = (config: WidthConfig) => JSON.stringify([
  config.widthKey, config.memory ?? 'local', config.columns.map(column => [column.id, column.label]),
]);
export const sumWidths = (values: Widths) => Object.values(values).reduce((n, value) => n + value, 0);
const columnOf = (config: WidthConfig, key: string) => config.columns.find(column => column.id === key)!;

export function readWidthRecord(config: WidthConfig, storage?: WidthStorage): Widths {
  try {
    const data: unknown = JSON.parse((storage ?? globalThis.localStorage).getItem(storageKey(config)) ?? 'null');
    if (!data || typeof data !== 'object' || Array.isArray(data)) return {};
    return Object.fromEntries(Object.entries(data).filter(([, value]) =>
      typeof value === 'number' && Number.isFinite(value) && value >= 0));
  } catch { return {}; }
}
export function readWidths(config: WidthConfig, storage?: WidthStorage): Widths {
  const values = readWidthRecord(config, storage);
  return Object.fromEntries(config.columns.filter(column => config.saved.includes(column.id) && values[column.id] >= column.minWidth)
    .map(column => [column.id, values[column.id]]));
}

// Fit only unsaved columns. A user's width is never reduced to fit a smaller viewport.
export function fitWidths(config: WidthConfig, area: number, saved: Widths = {},
  content: Widths = {}, heads: Widths = {}): Widths {
  const ids = config.columns.filter(column => column.id !== config.room);
  const floor = (column: WidthColumn) => Math.max(column.minWidth, heads[column.id] || 0);
  const values = Object.fromEntries(ids.map(column => [column.id, saved[column.id] ?? Math.max(
    floor(column), content[column.id] > 0 ? Math.min(column.maxWidth ?? 320, Math.ceil(content[column.id])) : column.width ?? floor(column),
  )]));
  const roomMin = Math.max(floor(columnOf(config, config.room)), saved[config.room] || 0);
  const spare = ids.filter(column => saved[column.id] === undefined)
    .reduce((n, column) => n + values[column.id] - floor(column), 0);
  const deficit = Math.max(0, sumWidths(values) + roomMin - area);
  const fraction = spare ? Math.min(1, deficit / spare) : 0;
  for (const column of ids) {
    if (saved[column.id] === undefined) values[column.id] -= (values[column.id] - floor(column)) * fraction;
  }
  values[config.room] = Math.max(roomMin, area - sumWidths(values));
  return values;
}

export function resizeRange(config: WidthConfig, values: Widths, key: string, area: number, heads: Widths = {}) {
  const ids = config.columns.map(column => column.id);
  const pair = ids.indexOf(config.room) > ids.indexOf(key) ? config.room : ids[ids.indexOf(key) + 1];
  const column = columnOf(config, pair);
  const floor = Math.min(values[pair], Math.max(column.minWidth, heads[pair] || 0));
  const low = columnOf(config, key).minWidth;
  const end = Math.max(low, values[key] + values[pair] - floor - Math.max(0, sumWidths(values) - area));
  return { pair, floor, low, end, high: Math.max(values[key], end) };
}

export function resizeWidths(config: WidthConfig, values: Widths, key: string, value: number,
  area: number, heads: Widths = {}): Widths {
  const range = resizeRange(config, values, key, area, heads);
  const next = Math.max(range.low, Math.round(value));
  const delta = next - values[key];
  const overflow = Math.max(0, sumWidths(values) - area);
  const taken = delta > 0 ? Math.min(delta, values[range.pair] - range.floor) : -Math.max(0, -delta - overflow);
  return { ...values, [key]: next, [range.pair]: values[range.pair] - taken };
}
