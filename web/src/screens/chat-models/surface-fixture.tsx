import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../../styles/tokens.css';
import '../../styles/astryx-tokens.css';
import '../../styles/base.css';
import '../../parts/controls/controls.css';
import { useLayoutEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { ChatComposer } from '@astryxdesign/core/Chat';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { ChatModelPicker, useChatModelState } from './index';
import type { ModelChoice, ModelSettings } from './index';
import { ConsoleDataProvider } from '../../data/context';
import { ConsoleStore } from '../../data/store';
import { ApiClient } from '../../data/api';
import { useViewport } from '../../shell/environment';
import { applyLanguage } from '../../app/language';

// Real rendered controls and overflowing content. Only media and server data are
// injected; native layout, top layer, focus, scroll anchoring and Aria are not replaced.
type ModelFixture = {
  mode(value: boolean): void;
  requests: { path: string; body: unknown }[];
  capability(levels: readonly string[], failure: string): void;
};

const selected: ModelChoice = { provider: 'codex', model: 'Beta', effort: 'high' };
let touch = false;
const media = new EventTarget();
const fixture: ModelFixture = {
  mode(value) { touch = value; media.dispatchEvent(new Event('change')); },
  requests: [],
  capability() {},
};

function settings(levels: readonly string[] = ['low', 'high'], failure = ''): ModelSettings {
  return { roles: { reviewer: [selected] }, models: {
    codex: Array.from({ length: 80 }, (_, i) => ({ id: i ? 'model-' + String(i).padStart(2, '0') : 'Beta', reasoning_efforts: levels,
      service_tiers: [{ id: 'priority' }], context_tokens: 12000, capability_lookup_failed: failure === 'lookup' })),
    status: failure === 'status' ? { codex: { ok: false } } : undefined } };
}

const noopSubmit = () => {};

function Fixture() {
  useViewport();
  const [config, setConfig] = useState(() => settings());
  const inputRef = useRef<HTMLTextAreaElement>(null), composeRef = useRef<HTMLDivElement>(null), conversationRef = useRef<HTMLDivElement>(null);
  const state = useChatModelState({ chat: 7, source: 'A', settings: config, room: { model: selected } });
  useLayoutEffect(() => { fixture.capability = (levels, failure) => setConfig(settings(levels, failure)); }, []);
  return <Theme theme={neutralTheme} mode="light"><div className="console-shell"><div ref={conversationRef} className="fixture-conversation">
    <button>바깥</button><div className="fixture-compose">
      <ChatComposer ref={composeRef} elevation="low" density="balanced" onSubmit={noopSubmit}
        input={<textarea ref={inputRef} aria-label="작성" defaultValue="미전송 초안" />}
        footerActions={<ChatModelPicker state={state} settings={config} providers={[{ id: 'codex', name: 'OpenAI', connected: true }]} scope="A/7" visible
          composeRef={composeRef} inputRef={inputRef} conversationRef={conversationRef} />} />
    </div></div></div></Theme>;
}

/** Real model picker; the browser test switches pointer media and capabilities through window.modelFixture. */
export async function mountModelSurfaceFixture() {
  document.documentElement.dataset.palette = 'light';
  document.documentElement.dataset.scheme = 'light';
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  const realMedia = window.matchMedia.bind(window);
  Object.defineProperty(media, 'matches', { get: () => touch });
  window.matchMedia = query => (query.includes('pointer: coarse') ? media as MediaQueryList : realMedia(query));
  Object.assign(window, { modelFixture: fixture });
  const store = new ConsoleStore(new ApiClient(async (path, init) => {
    const body = JSON.parse(String(init.body));
    fixture.requests.push({ path, body });
    return new Response(JSON.stringify({ model: body.model }));
  }));
  createRoot(document.getElementById('root')!).render(<ConsoleDataProvider store={store}><Fixture /></ConsoleDataProvider>);
}
