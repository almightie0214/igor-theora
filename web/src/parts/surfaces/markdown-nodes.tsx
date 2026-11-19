import { Children, cloneElement, isValidElement } from 'react';
import type { ReactNode } from 'react';
import { useMarkdownIdentities } from './markdown-identity';
import type { MarkdownIdentity, MarkdownIdentityInput, MarkdownIdentitySnapshot } from './markdown-identity';

type Prepared = { node: ReactNode; shape: unknown; input: MarkdownIdentityInput; children: Prepared[] };
function prepare(node: ReactNode): Prepared {
  if (!isValidElement<Record<string, unknown> & { children?: ReactNode }>(node)) {
    const shape = [typeof node, node];
    return { node, shape, input: { kind: typeof node, signature: JSON.stringify(shape), hints: [], children: [] }, children: [] };
  }
  const children = Children.toArray(node.props.children).map(prepare);
  const values = Object.fromEntries(Object.entries(node.props).filter(([key, value]) =>
    key !== 'children' && key !== 'identityKey' && (['string', 'number', 'boolean'].includes(typeof value) || key === 'head' || key === 'rows')));
  const shape = [typeof node.type === 'function' ? node.type.name : String(node.type), values, children.map(child => child.shape)];
  const hints = children.flatMap(child => [child.input.signature, ...child.input.hints]);
  if (typeof node.props.href === 'string') hints.push('href:' + node.props.href);
  if (Array.isArray(node.props.head)) hints.push('table:' + JSON.stringify(node.props.head));
  if (Array.isArray(node.props.rows)) hints.push(...node.props.rows.map(row => 'row:' + JSON.stringify(row)));
  return { node, shape, children, input: { kind: node.type, signature: JSON.stringify(shape), hints, children: children.map(child => child.input) } };
}
function paint(prepared: Prepared, identity: MarkdownIdentity, scope: string): ReactNode {
  const element = prepared.node;
  if (!isValidElement<Record<string, unknown>>(element)) return element;
  const key = scope + ':' + identity.id;
  const props = { key, ...('identityKey' in element.props ? { identityKey: key } : {}) };
  const children = prepared.children.map((child, index) => paint(child, identity.children[index], scope));
  return 'children' in element.props ? cloneElement(element, props, ...children) : cloneElement(element, props);
}
export function markdownIdentityOf(nodes: ReactNode): MarkdownIdentityInput {
  return prepare(<>{nodes}</>).input;
}
/** Parsed content has no positional keys. Only this boundary assigns React keys,
 * including the table identity used by its scroll restoration. */
export function useStableMarkdownNodes(nodes: ReactNode, scope: string, documents?: Map<string, MarkdownIdentitySnapshot>) {
  const prepared = Children.toArray(nodes).map(prepare);
  const identities = useMarkdownIdentities(prepared.map(item => item.input), scope, documents);
  return prepared.map((item, index) => paint(item, identities[index], scope));
}
export function StableMarkdownContent({ nodes, scope }: { nodes: ReactNode; scope: string }) {
  return <>{useStableMarkdownNodes(nodes, scope)}</>;
}
