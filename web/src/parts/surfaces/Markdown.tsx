import { useId } from 'react';
import { markdownBlocks } from './markdown-blocks';
import type { MarkdownContext } from './markdown-place';
import './surfaces.css';
import { MarkdownMemoryBoundary, useMarkdownDocumentMemory } from './markdown-memory';
import { useStableMarkdownNodes } from './markdown-nodes';

type MarkdownProps = MarkdownContext & { text: string | null | undefined };
function MarkdownDocument({ text, ...context }: MarkdownProps) {
  const documents = useMarkdownDocumentMemory(), instance = useId();
  const parsed = markdownBlocks((text ?? '').replace(/\r\n?/g, '\n').split('\n'), context);
  const nodes = useStableMarkdownNodes(parsed, JSON.stringify([context.project, context.scope ?? instance]), documents);
  return <div className="surface-markdown">{nodes}</div>;
}
export function Markdown(props: MarkdownProps) {
  return <MarkdownMemoryBoundary project={props.project ?? ''}><MarkdownDocument {...props} /></MarkdownMemoryBoundary>;
}
