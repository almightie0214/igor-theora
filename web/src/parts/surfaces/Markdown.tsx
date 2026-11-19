import { markdownBlocks } from './markdown-blocks';
import type { MarkdownContext } from './markdown-place';
import './surfaces.css';
import { MarkdownMemoryBoundary } from './markdown-memory';

export function Markdown({ text, ...context }: MarkdownContext & { text: string | null | undefined }) {
  return <MarkdownMemoryBoundary project={context.project ?? ''}>
    <div className="surface-markdown">{markdownBlocks((text ?? '').replace(/\r\n?/g, '\n').split('\n'), context)}</div>
  </MarkdownMemoryBoundary>;
}
