import { useLayoutEffect, useState } from 'react';

export type MarkdownIdentityInput = {
  kind: unknown; signature: string; hints: readonly string[]; children: readonly MarkdownIdentityInput[];
};
export type MarkdownIdentity = Omit<MarkdownIdentityInput, 'children'> & {
  id: string; children: readonly MarkdownIdentity[];
};
export type MarkdownIdentitySnapshot = { scope: string; serial: number; nodes: readonly MarkdownIdentity[] };

/** Markdown has no field ids: raw headers (plus equal-name occurrence) define its schema.
 * These ids are reproducible on every mount and do not depend on render history. */
export function markdownColumnIds(head: readonly string[]): string[] {
  const counts = new Map<string, number>();
  return head.map(label => {
    const occurrence = counts.get(label) ?? 0;
    counts.set(label, occurrence + 1);
    return 'column-' + encodeURIComponent(JSON.stringify([label, occurrence]));
  });
}

function overlap(left: MarkdownIdentityInput, right: MarkdownIdentityInput) {
  const hints = new Set(left.hints);
  return right.hints.reduce((score, hint) => score + Number(hints.has(hint)), 0);
}
function compatible(left: MarkdownIdentityInput, right: MarkdownIdentityInput) {
  if (left.kind !== right.kind) return false;
  const targets = (node: MarkdownIdentityInput) => node.hints.filter(hint => hint.startsWith('href:'));
  const a = targets(left), b = targets(right);
  return !a.length || !b.length || a.some(target => b.includes(target));
}
/** Match unchanged siblings before matching edited siblings, so an insertion cannot
 * steal an existing node. Descendant content/targets identify edited containers. */
function reconcile(previous: readonly MarkdownIdentity[], inputs: readonly MarkdownIdentityInput[], issue: () => string): MarkdownIdentity[] {
  const unused = new Set(previous), matches = new Map<MarkdownIdentityInput, MarkdownIdentity>();
  const assign = (input: MarkdownIdentityInput, old: MarkdownIdentity | undefined) => {
    if (old) { matches.set(input, old); unused.delete(old); }
  };
  for (const input of inputs) assign(input, [...unused].find(old => old.kind === input.kind && old.signature === input.signature));
  const candidates = inputs.filter(input => !matches.has(input)).flatMap(input => [...unused]
    .filter(old => old.kind === input.kind).map(old => ({ input, old, score: overlap(old, input) })))
    .filter(pair => pair.score > 0).sort((a, b) => b.score - a.score);
  for (const { input, old } of candidates) {
    if (!matches.has(input) && unused.has(old)) assign(input, old);
  }
  for (const input of inputs) {
    if (!matches.has(input)) assign(input, [...unused].find(old => compatible(old, input)));
  }
  return inputs.map(input => {
    const old = matches.get(input);
    return { ...input, id: old?.id ?? issue(), children: reconcile(old?.children ?? [], input.children, issue) };
  });
}
function same(previous: readonly MarkdownIdentity[], inputs: readonly MarkdownIdentityInput[]) {
  return previous.length === inputs.length && inputs.every((input, index) =>
    input.kind === previous[index].kind && input.signature === previous[index].signature);
}
function update(previous: MarkdownIdentitySnapshot, inputs: readonly MarkdownIdentityInput[], scope: string): MarkdownIdentitySnapshot {
  let serial = previous.serial;
  const nodes = reconcile(previous.scope === scope ? previous.nodes : [], inputs, () => 'md-' + ++serial);
  return { scope, serial, nodes };
}
/** One identity owner for rendered blocks, inline nodes, list items and table rows.
 * The conditional render update is pure and commits keys with the new document. */
export function useMarkdownIdentities(inputs: readonly MarkdownIdentityInput[], scope: string,
  documents?: Map<string, MarkdownIdentitySnapshot>) {
  const [snapshot, setSnapshot] = useState(() => documents?.get(scope) ?? update({ scope, serial: 0, nodes: [] }, inputs, scope));
  useLayoutEffect(() => { documents?.set(scope, snapshot); }, [documents, scope, snapshot]);
  if (snapshot.scope !== scope || !same(snapshot.nodes, inputs)) {
    const previous = snapshot.scope === scope ? snapshot
      : documents?.get(scope) ?? { scope, serial: 0, nodes: [] };
    const next = update(previous, inputs, scope);
    setSnapshot(next);
    return next.nodes;
  }
  return snapshot.nodes;
}
