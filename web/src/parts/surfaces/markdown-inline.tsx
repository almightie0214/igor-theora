import type { ReactNode } from 'react';
import { markdownPlace } from './markdown-place';
import type { MarkdownContext } from './markdown-place';

function placeLink(url: string, context: MarkdownContext, label?: ReactNode) {
  const place = markdownPlace(url, context);
  if (!place) return;
  return <a href={place.href} data-source={place.goal ? place.source : undefined} data-design-goal={place.goal}
    onClick={place.goal && context.onGoal ? event => {
      event.preventDefault(); context.onGoal?.(place.goal!, place.source);
    } : undefined}>{label ?? place.name}</a>;
}
function explicitLink(label: string, url: string, context: MarkdownContext, links: boolean): ReactNode {
  const name = markdownInline(label, context, false);
  if (!links) return name;
  if (url.startsWith('theora://')) return placeLink(url, context, name) ?? name;
  const external = /^https?:\/\//i.test(url);
  const safe = external || !/^(?:[a-z][a-z\d+.-]*:|\/\/|\\)/i.test(url);
  return safe && !/[\x00-\x1f\x7f\s\\]/.test(url)
    ? <a href={url} target={external ? '_blank' : undefined} rel="noopener noreferrer">{name}</a> : name;
}
/** Plain strings become React text, never HTML. Link labels recursively disable links. */
export function markdownInline(text: string, context: MarkdownContext = {}, links = true): ReactNode[] {
  const pattern = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)]+)\)|(theora:\/\/[A-Za-z0-9/?=&%._~-]+)/g;
  const result: ReactNode[] = [];
  let start = 0;
  for (const match of text.matchAll(pattern)) {
    result.push(text.slice(start, match.index));
    const [, code, bold, label, url, bare] = match;
    let node: ReactNode;
    if (code !== undefined) node = <code>{code}</code>;
    else if (bold !== undefined) node = <strong>{markdownInline(bold, context, links)}</strong>;
    else if (bare !== undefined) {
      const value = bare.replace(/[.,]+$/, '');
      node = <>{links ? placeLink(value, context) ?? value : value}{bare.slice(value.length)}</>;
    } else node = explicitLink(label, url, context, links);
    result.push(<span key={match.index}>{node}</span>);
    start = match.index + match[0].length;
  }
  result.push(text.slice(start));
  return result;
}
