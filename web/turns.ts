import type { Item, ToolCall, WordOutline } from './conversation'

/** What happened from one word of the person to the next. rows are the events that hold its calls. */
export interface Turn { seq?: number; rows: number[]; calls: ToolCall[] }
/** An item as the chat draws it: the turn's one line, or an event with the turn it belongs to. */
export type Row = {item: Item; turn: Turn; line?: boolean}

/** Puts one line for all the calls of a turn at its top. The first item may belong to a word on an earlier page.
 * What the model thought is left out for a person who hides it. */
export function turnRows(items: Item[], words: WordOutline[], hideThoughts: boolean): Row[] {
  const rows: Row[] = []
  const known = items.find(it => it.kind === 'human' && it.seq != null)?.seq
  let start = 0, turn: Turn = {seq: known === undefined ? words.at(-1)?.seq : words[words.findIndex(w => w.seq === known) - 1]?.seq, rows: [], calls: []}
  for (const it of items) {
    const item = hideThoughts && it.calls ? {...it, calls: it.calls.filter(c => c.kind !== 'think')} : it
    if (item.calls && !item.calls.length) continue
    const begins = ['human', 'rewind', 'fresh'].includes(item.kind)
    // An answer given again belongs to the turn of the word that stands before it.
    if (begins && !item.rewound?.again) turn = {seq: item.seq, rows: [], calls: []}
    if (item.calls?.length) {
      if (!turn.rows.length) rows.splice(start, 0, {item: rows[start]?.item ?? item, turn, line: true})
      turn.rows.push(item.id)
      turn.calls.push(...item.calls)
    }
    rows.push({item, turn})
    if (begins) start = rows.length
  }
  return rows
}
