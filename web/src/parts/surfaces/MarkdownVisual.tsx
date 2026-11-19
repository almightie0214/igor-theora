import { useEffect, useRef } from 'react';
import { t } from '../../app/language';

function visualDocument(raw: string) {
  const style = getComputedStyle(document.documentElement);
  const colors = 'color-scheme:' + style.colorScheme + ';' +
    ['--text', '--text-sub', '--bg-sub', '--line', '--accent', '--done', '--warn', '--blocked']
      .map(name => `${name}:${style.getPropertyValue(name)};`).join('');
  // /visual owns the sandbox CSP; keep its existing height-message protocol.
  const head = `<style>:root{${colors}}body{margin:0;background:transparent;color:var(--text);font:400 14px/23px Pretendard,system-ui,"Malgun Gothic",sans-serif}</style>` +
    `<script>(()=>{const height=()=>parent.postMessage({mdVisualHeight:document.documentElement.scrollHeight},'*');addEventListener('load',height);new ResizeObserver(height).observe(document.documentElement);})();</script>`;
  return '/visual#' + encodeURIComponent(head + raw);
}
export function MarkdownVisual({ code }: { code: string }) {
  const frame = useRef<HTMLIFrameElement>(null);
  useEffect(() => {
    const resize = (event: MessageEvent) => {
      const height: unknown = event.data?.mdVisualHeight;
      if (event.source !== frame.current?.contentWindow || typeof height !== 'number' || !Number.isFinite(height) || height < 0) return;
      frame.current.style.height = Math.ceil(height) + 'px';
    };
    window.addEventListener('message', resize);
    return () => window.removeEventListener('message', resize);
  }, []);
  if (code.length > 200000) return <pre><code>{code}</code></pre>;
  return <div className="surface-markdown-visual"><iframe ref={frame} sandbox="allow-scripts" src={visualDocument(code)} title={t('그림')} /></div>;
}
