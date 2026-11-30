import { readPreference, writePreference } from '../../shell/environment';

export const PROJECT_ORDER_KEY = 'workspace:order:projects';

export function goalOrderKey(projectId: string): string {
  return `workspace:order:goals:${projectId}`;
}

export function parseOrder(raw: string | null): readonly string[] {
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const seen = new Set<string>();
    const result: string[] = [];
    for (const entry of parsed) {
      if (typeof entry !== 'string' || !entry || seen.has(entry)) continue;
      seen.add(entry);
      result.push(entry);
    }
    return result;
  } catch {
    return [];
  }
}

export function readOrder(key: string): readonly string[] {
  return parseOrder(readPreference(key));
}

export function writeOrder(key: string, order: readonly string[]): void {
  writePreference(key, JSON.stringify(order));
}

/** Keeps saved items that still exist and appends newly appeared items at the end. */
export function mergeOrder(saved: readonly string[], current: readonly string[]): string[] {
  const present = new Set(current);
  const seen = new Set<string>();
  const result: string[] = [];
  for (const key of saved) {
    if (!present.has(key) || seen.has(key)) continue;
    seen.add(key);
    result.push(key);
  }
  for (const key of current) {
    if (seen.has(key)) continue;
    seen.add(key);
    result.push(key);
  }
  return result;
}

export function orderByKeys<T>(
  items: readonly T[],
  keyOf: (item: T) => string,
  saved: readonly string[],
): T[] {
  if (items.length <= 1) return [...items];
  const byKey = new Map<string, T>();
  const keys: string[] = [];
  for (const item of items) {
    const key = keyOf(item);
    if (byKey.has(key)) continue;
    byKey.set(key, item);
    keys.push(key);
  }
  return mergeOrder(saved, keys).map(key => byKey.get(key)!);
}

/** Moves fromKey relative to toKey. Without an explicit position, moving down places after and moving up places before. */
export function moveOrder(
  keys: readonly string[],
  fromKey: string,
  toKey: string,
  position?: 'before' | 'after',
): string[] | null {
  const fromIndex = keys.indexOf(fromKey);
  const toIndex = keys.indexOf(toKey);
  if (fromIndex < 0 || toIndex < 0 || fromKey === toKey) return null;
  const next = keys.filter(key => key !== fromKey);
  const targetIndex = next.indexOf(toKey);
  const insertAt = position === 'before'
    ? targetIndex
    : position === 'after'
      ? targetIndex + 1
      : targetIndex + (fromIndex < toIndex ? 1 : 0);
  next.splice(insertAt, 0, fromKey);
  return next.every((key, index) => key === keys[index]) ? null : next;
}

export function moveOrderWithinVisible(
  allKeys: readonly string[],
  visibleKeys: readonly string[],
  key: string,
  delta: -1 | 1,
): string[] | null {
  const index = visibleKeys.indexOf(key);
  const targetIndex = index + delta;
  if (index < 0 || targetIndex < 0 || targetIndex >= visibleKeys.length) return null;
  return moveOrder(allKeys, key, visibleKeys[targetIndex]);
}
