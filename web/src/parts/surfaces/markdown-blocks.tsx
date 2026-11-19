import type { ReactNode } from 'react';
import { createElement } from 'react';
import { markdownInline } from './markdown-inline';
import type { MarkdownContext } from './markdown-place';
import { MarkdownVisual } from './MarkdownVisual';
import { MarkdownTable } from './MarkdownTable';

const itemPattern = /^( {0,4})(-|\d+\.) +(.*)$/;
export const markdownCells = (line: string) => line.trim().replace(/^\||(?<!\\)\|$/g, '')
  .split(/(?<!\\)\|/).map(cell => cell.trim().replace(/\\\|/g, '|'));
const tableStart = (lines: string[], index: number) => lines[index].includes('|') && !!lines[index + 1]
  && markdownCells(lines[index + 1]).every(cell => /^:?-{3,}:?$/.test(cell));
function list(lines: string[], start: number, context: MarkdownContext, depth = 0): { node: ReactNode; end: number } {
  const first = itemPattern.exec(lines[start])!, indent = first[1].length, tag = first[2] === '-' ? 'ul' : 'ol';
  const items: ReactNode[] = [];
  let index = start;
  while (index < lines.length) {
    const item = itemPattern.exec(lines[index]);
    if (!item || item[1].length !== indent || (item[2] === '-' ? 'ul' : 'ol') !== tag) break;
    const check = /^\[([ xX])\] +(.*)$/.exec(item[3]);
    const body = check ? <><input type="checkbox" disabled checked={check[1] !== ' '} readOnly /> {markdownInline(check[2], context)}</>
      : markdownInline(item[3], context);
    const key = index++;
    let nested: ReactNode;
    if (depth === 0 && (itemPattern.exec(lines[index] ?? '')?.[1].length ?? 0) > indent) {
      const result = list(lines, index, context, 1); nested = result.node; index = result.end;
    }
    items.push(<li key={key}>{body}{nested}</li>);
  }
  return { node: createElement(tag, null, items), end: index };
}
function fence(lines: string[], start: number) {
  let index = start + 1;
  const code: string[] = [];
  while (index < lines.length && !/^```\s*$/.test(lines[index])) code.push(lines[index++]);
  const body = code.join('\n');
  return { node: /^```(?:svg|html)$/.test(lines[start]) ? <MarkdownVisual code={body} /> : <pre><code>{body}</code></pre>,
    end: index < lines.length ? index + 1 : index };
}
function table(lines: string[], start: number, context: MarkdownContext) {
  const head = markdownCells(lines[start]), rows: string[][] = [];
  let index = start + 2;
  while (index < lines.length && lines[index].includes('|')) rows.push(markdownCells(lines[index++]));
  return { node: <MarkdownTable head={head} rows={rows} context={context} position={start} />, end: index };
}
function quote(lines: string[], start: number, context: MarkdownContext) {
  const source: string[] = [];
  let index = start;
  while (index < lines.length && /^> ?/.test(lines[index])) source.push(lines[index++].replace(/^> ?/, ''));
  return { node: <blockquote>{markdownBlocks(source, context)}</blockquote>, end: index };
}
function paragraph(lines: string[], start: number, context: MarkdownContext) {
  const source = [lines[start]];
  let index = start + 1;
  while (index < lines.length && lines[index].trim() && !/^(?:#{1,4} |```|>)/.test(lines[index]) && !itemPattern.test(lines[index])) {
    if (tableStart(lines, index)) break;
    source.push(lines[index++]);
  }
  return { node: <p>{markdownInline(source.join('\n'), context)}</p>, end: index };
}
export function markdownBlocks(lines: string[], context: MarkdownContext): ReactNode[] {
  const parts: ReactNode[] = [];
  let index = 0;
  while (index < lines.length) {
    const line = lines[index];
    if (!line.trim()) { index++; continue; }
    const heading = /^(#{1,4}) +(.*)$/.exec(line);
    if (heading) {
      parts.push(createElement('h' + heading[1].length, { key: index }, markdownInline(heading[2], context))); index++; continue;
    }
    const result = block(lines, index, context);
    parts.push(<div className="surface-markdown-block" key={index}>{result.node}</div>); index = result.end;
  }
  return parts;
}
function block(lines: string[], index: number, context: MarkdownContext) {
  const line = lines[index];
  if (/^```/.test(line)) return fence(lines, index);
  if (/^> ?/.test(line)) return quote(lines, index, context);
  if (tableStart(lines, index)) return table(lines, index, context);
  if (itemPattern.test(line)) return list(lines, index, context);
  return paragraph(lines, index, context);
}
