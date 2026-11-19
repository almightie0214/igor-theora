export const actions = ['back', 'forward', 'top', 'bottom', 'reload', 'new-chat', 'tasks', 'done', 'usage', 'settings'] as const;
export type Action = typeof actions[number];
export type Binding = { sequence: string; action: Action };
export type Preferences = { enabled: boolean; bindings: Binding[] };
export type Point = { x: number; y: number };
export type Stroke = Point & { sequence: string; points: Point[] };
type Contact = { clientX: number; clientY: number };
const arrows: Record<string, string> = { L: '←', R: '→', U: '↑', D: '↓' };
export const gestureArrows = (sequence: string) => sequence.replace(/[LRUD]/g, c => arrows[c]);
export function normalizeSequence(value: unknown): string {
  if (typeof value !== 'string') throw new TypeError('invalid sequence');
  const sequence = value.replace(/\s/g, '').replace(/[lrud]/g, c => c.toUpperCase())
    .replace(/[←→↑↓]/g, c => ({ '←': 'L', '→': 'R', '↑': 'U', '↓': 'D' })[c]!);
  if (!/^[LRUD]+$/.test(sequence)) throw new TypeError('invalid sequence');
  return sequence.replace(/([LRUD])\1+/g, '$1');
}
export function startStroke(point: Contact): Stroke {
  return { x: point.clientX, y: point.clientY, sequence: '', points: [{ x: point.clientX, y: point.clientY }] };
}
export function sampleStroke(stroke: Stroke, point: Contact) {
  const x = point.clientX, y = point.clientY, last = stroke.points.at(-1)!;
  if (x !== last.x || y !== last.y) stroke.points.push({ x, y });
  const dx = x - stroke.x, dy = y - stroke.y;
  if (Math.hypot(dx, dy) < 6 || Math.abs(dx) === Math.abs(dy)) return;
  const direction = Math.abs(dx) > Math.abs(dy) ? (dx < 0 ? 'L' : 'R') : (dy < 0 ? 'U' : 'D');
  if (!stroke.sequence.endsWith(direction)) stroke.sequence += direction;
  stroke.x = x; stroke.y = y;
}
function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new TypeError('invalid preferences');
  return value as Record<string, unknown>;
}
export function validatePreferences(value: unknown): Preferences {
  const input = record(value);
  if (typeof input.enabled !== 'boolean') throw new TypeError('invalid enabled');
  if (!Array.isArray(input.bindings)) throw new TypeError('invalid bindings');
  const seen = new Set<string>();
  const bindings = Array.from(input.bindings, (value: unknown): Binding => {
    const binding = record(value), sequence = normalizeSequence(binding.sequence);
    if (seen.has(sequence)) throw new TypeError('duplicate sequence');
    if (!actions.includes(binding.action as Action)) throw new TypeError('invalid action');
    seen.add(sequence);
    return { sequence, action: binding.action as Action };
  });
  return { enabled: input.enabled, bindings };
}
