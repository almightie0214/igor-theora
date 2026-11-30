import { createContext, useContext, useMemo } from 'react';
import type { ReactNode } from 'react';
import { Markdown } from '@astryxdesign/core/Markdown';
import type { MarkdownComponents, MarkdownInlinePlugin } from '@astryxdesign/core/Markdown';
import { MarkdownLinksContext, MarkdownVisual, markdownPlace } from '../../../parts/surfaces';
import type { MarkdownContext } from '../../../parts/surfaces';
import './turns.css';

type ChatMarkdownProps = Omit<MarkdownContext, 'scope'> & {
  text: string | null | undefined;
};

const ChatMarkdownContext = createContext<MarkdownContext>({});
const InsideLinkContext = createContext(false);

function renderPlaceAnchor(url: string, context: MarkdownContext, label?: ReactNode) {
  const place = markdownPlace(url, context);
  if (!place) return null;
  return (
    <a
      href={place.href}
      data-source={place.goal ? place.source : undefined}
      data-design-goal={place.goal}
      onClick={place.goal && context.onGoal ? event => {
        event.preventDefault();
        context.onGoal?.(place.goal!, place.source);
      } : undefined}
    >
      {label ?? place.name}
    </a>
  );
}

function isSafeLinkHref(href: string): { safe: boolean; external: boolean } {
  const external = /^https?:\/\//i.test(href);
  const safe = external || !/^(?:[a-z][a-z\d+.-]*:|\/\/|\\)/i.test(href);
  return { safe: safe && !/[\x00-\x1f\x7f\s\\]/.test(href), external };
}

function ChatCode({ code, language }: { code: string; language?: string }) {
  if (language === 'svg' || language === 'html') return <MarkdownVisual code={code} />;
  return <pre className="chat-markdown-code"><code>{code}</code></pre>;
}

function ChatLink({ href, children }: { href: string; children: ReactNode }) {
  const context = useContext(ChatMarkdownContext);
  const label = <InsideLinkContext value={true}>{children}</InsideLinkContext>;
  if (href.startsWith('theora://')) return renderPlaceAnchor(href, context, label) ?? label;
  const { safe, external } = isSafeLinkHref(href);
  if (!safe) return label;
  return (
    <a href={href} target={external ? '_blank' : undefined} rel="noopener noreferrer">
      {label}
    </a>
  );
}

function ChatImage({ src, alt }: { src: string; alt: string }) {
  const insideLink = useContext(InsideLinkContext);
  const label = alt || src;
  if (insideLink) return <>{label}</>;
  return <ChatLink href={src}>{label}</ChatLink>;
}

function BareTheoraPlace({ url }: { url: string }) {
  const insideLink = useContext(InsideLinkContext);
  const context = useContext(ChatMarkdownContext);
  if (insideLink) return <>{url}</>;
  return renderPlaceAnchor(url, context) ?? <>{url}</>;
}

const chatMarkdownComponents: Partial<MarkdownComponents> = {
  code: ChatCode,
  link: ChatLink,
  image: ChatImage,
};

const theoraInlinePlugins: MarkdownInlinePlugin[] = [{
  pattern: /theora:\/\/[A-Za-z0-9/?=&%._~-]+/g,
  getEndIndex: (_text, match) => {
    const trimmed = match[0].replace(/[.,]+$/, '');
    return trimmed.length > 'theora://'.length ? (match.index ?? 0) + trimmed.length : false;
  },
  render: (match, key) => <BareTheoraPlace key={key} url={match[0].replace(/[.,]+$/, '')} />,
}];

/** Astryx compact Markdown for chat replies and work-event markdown bodies without runtime CodeBlock styles. */
export function ChatMarkdown({ text, project, projects, onGoal }: ChatMarkdownProps) {
  const defaults = useContext(MarkdownLinksContext);
  const context = useMemo<MarkdownContext>(() => ({
    project,
    projects: projects ?? defaults.projects,
    onGoal: onGoal ?? defaults.onGoal,
  }), [project, projects, onGoal, defaults.projects, defaults.onGoal]);
  return (
    <ChatMarkdownContext value={context}>
      <Markdown
        className="chat-markdown"
        density="compact"
        components={chatMarkdownComponents}
        inlinePlugins={theoraInlinePlugins}
      >
        {text ?? ''}
      </Markdown>
    </ChatMarkdownContext>
  );
}
