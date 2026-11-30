import { describe, expect, it } from 'vitest';
import { BoardRowStore, sameStructuralItems } from './rowStore';
import type { RowSlot, StructuralGroup } from './rowStore';
import type { BoardRow } from './TaskCells';

function row(id: string, extra: Partial<BoardRow> = {}): BoardRow {
  return {
    id, goal: 'g', project: 'A', title: `Task ${id}`, seq: 1, status: 'ready',
    hint: '', goalLabel: 'AL-1', human_questions: [], pending_inputs: [], ...extra,
  } as BoardRow;
}

function slot(task: BoardRow, sortGoal = 'AL-000000000001'): RowSlot {
  return {
    key: `${task.project}/${task.goal}/${task.id}`,
    sortProject: task.project_name || task.project,
    sortGoal,
    sortSeq: task.seq ?? 0,
    initial: task,
  };
}

function group(structuralKey: string, slots: RowSlot[]): StructuralGroup {
  return {
    type: 'group', id: 'status-pending', label: '대기', count: slots.length, structuralKey,
    rows: slots.map(value => ({ id: value.key, textValue: value.initial.title, value })),
  };
}

describe('BoardRowStore', () => {
  it('notifies only subscribers whose row reference or textValue changed', () => {
    const store = new BoardRowStore();
    const keyOf = (task: BoardRow) => `${task.project}/${task.goal}/${task.id}`;
    const textOf = (task: BoardRow) => `${task.project} · ${task.title}`;
    const a = row('a'), b = row('b');
    let aCalls = 0, bCalls = 0;
    const textUpdates: [string, string][] = [];
    const unsubA = store.subscribe(keyOf(a), () => { aCalls++; });
    const unsubB = store.subscribe(keyOf(b), () => { bCalls++; });
    const unsubText = store.rowText.subscribe((key, value) => { textUpdates.push([String(key), value]); });

    store.publish([a, b], keyOf, textOf);
    expect(aCalls).toBe(0);
    expect(bCalls).toBe(0);
    expect(store.rowText.read(keyOf(b))).toBe('A · Task b');
    textUpdates.length = 0;

    const bNext = row('b', { title: 'Updated B' });
    store.publish([a, bNext], keyOf, textOf);
    expect(aCalls).toBe(0);
    expect(bCalls).toBe(1);
    expect(store.read(slot(b)).title).toBe('Updated B');
    expect(store.read(slot(a))).toBe(a);
    expect(store.rowText.read(keyOf(b))).toBe('A · Updated B');
    expect(textUpdates).toEqual([[keyOf(b), 'A · Updated B']]);

    unsubA();
    unsubB();
    unsubText();
  });
});

describe('sameStructuralItems', () => {
  it('treats in-place row payload changes as structurally identical and detects order, sort, count, and key changes', () => {
    const a = row('a', { seq: 1 }), b = row('b', { seq: 2 });
    const base = [group('ko|대기|2|0||true', [slot(a), slot(b)])];
    const inPlace = [group('ko|대기|2|0||true', [slot(a), slot(row('b', { seq: 2, title: 'Renamed B', hint: 'stage' }))])];
    const reordered = [group('ko|대기|2|0||true', [slot(b), slot(a)])];
    const sortChanged = [group('ko|대기|2|0||true', [slot(a), slot(row('b', { seq: 99 }))])];
    const projectSortChanged = [group('ko|대기|2|0||true', [slot(a), slot(row('b', { seq: 2, project_name: 'Beta' }))])];
    const countChanged = [group('ko|대기|1|0||true', [slot(a)])];
    const groupMetaChanged = [group('ko|대기|2|1||true', [slot(a), slot(b)])];

    expect(sameStructuralItems(base, inPlace)).toBe(true);
    expect(sameStructuralItems(base, reordered)).toBe(false);
    expect(sameStructuralItems(base, sortChanged)).toBe(false);
    expect(sameStructuralItems(base, projectSortChanged)).toBe(false);
    expect(sameStructuralItems(base, countChanged)).toBe(false);
    expect(sameStructuralItems(base, groupMetaChanged)).toBe(false);
  });
});
