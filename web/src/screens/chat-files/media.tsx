import type { ReactNode } from 'react';
import { isPhotoMime } from './files';

export function bubbleMediaGroups<T extends { mime: string }>(items: readonly T[]): T[][] {
  const rows: T[][] = [];
  let pending: T[] = [];
  for (const item of items) {
    if (!isPhotoMime(item.mime)) {
      if (pending.length) rows.push(pending);
      rows.push([item]); pending = [];
    } else {
      pending.push(item);
      if (pending.length === 2) { rows.push(pending); pending = []; }
    }
  }
  if (pending.length) rows.push(pending);
  return rows;
}
export function BubbleFiles<T extends { id: string | number; mime: string }>({ items, render }: {
  items: readonly T[]; render: (item: T) => ReactNode;
}) {
  if (!items.length) return null;
  return <div className="chat-files chat-bubble-files">
    {bubbleMediaGroups(items).map(row => <div key={row[0].id} className="chat-media-row">
      {row.map(item => <div key={item.id} className="chat-media-cell">{render(item)}</div>)}
    </div>)}
  </div>;
}
