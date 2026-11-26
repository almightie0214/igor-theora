import { useContext, useId } from 'react';
import { markdownBlocks } from './markdown-blocks';
import { MarkdownLinksContext } from './markdown-place';
import type { MarkdownContext } from './markdown-place';
import './surfaces.css';
import { MarkdownMemoryBoundary, useMarkdownIdentityMemory } from './markdown-memory';
import { useStableMarkdownNodes } from './markdown-nodes';

type MarkdownProps = MarkdownContext & { text: string | null | undefined };
function MarkdownDocument({ text, ...props }: MarkdownProps) {
  const documents = useMarkdownIdentityMemory(), instance = useId();
  const defaults = useContext(MarkdownLinksContext);
  const context: MarkdownContext = {
    ...props,
    projects: props.projects ?? defaults.projects,
    onGoal: props.onGoal ?? defaults.onGoal,
  };
  const parsed = markdownBlocks((text ?? '').replace(/\r\n?/g, '\n').split('\n'), context);
  const nodes = useStableMarkdownNodes(parsed, JSON.stringify([context.project, context.scope ?? instance]), documents);
  return <div className="surface-markdown">{nodes}</div>;
}
export function Markdown(props: MarkdownProps) {
  return <MarkdownMemoryBoundary project={props.project ?? ''}><MarkdownDocument {...props} /></MarkdownMemoryBoundary>;
}
