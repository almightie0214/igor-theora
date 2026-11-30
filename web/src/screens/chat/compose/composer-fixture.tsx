import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../../../styles/tokens.css';
import '../../../styles/astryx-tokens.css';
import '../../../styles/base.css';
import '../../../parts/controls/controls.css';
import '../../../parts/surfaces/surfaces.css';
import '../chat.css';
import { createRoot } from 'react-dom/client';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { applyLanguage } from '../../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { HeaderServices } from '../../../header/HeaderServices';
import { ReloadBoundary } from '../../../header/ReloadBoundary';
import type { Target } from '../../workspace/navigation';
import { ChatSessionContext, useSession } from '../session';
import type { ChatRead } from '../types';
import { ComposeProvider } from './ComposeProvider';
import { ComposerSession } from './ComposerSession';
import { ChatComposer } from './ChatComposer';
import { ComposeStorageContext } from './storage';
import type { ComposeStorage, Draft } from './storage';

type FixtureOptions = {
  theme: 'light' | 'dark';
  kind: 'chat' | 'new';
  used: number | null;
  pendingChoice: boolean;
};

function readOptions(): FixtureOptions {
  const params = new URLSearchParams(window.location.search);
  const usedRaw = params.get('used');
  const used = usedRaw === 'none' ? null : usedRaw !== null ? Number(usedRaw) : 38000;
  return {
    theme: params.get('theme') === 'dark' ? 'dark' : 'light',
    kind: params.get('kind') === 'new' ? 'new' : 'chat',
    used: Number.isFinite(used) ? used : null,
    pendingChoice: params.get('pendingChoice') === '1',
  };
}

function createMemoryStorage(): ComposeStorage {
  const values = new Map<string, Draft>();
  return {
    async load(key: string) { return values.get(key); },
    async save(key: string, value: Draft) { values.set(key, structuredClone(value)); },
  };
}

function createFixtureStore(writes: string[]) {
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const selected = { provider: 'codex', model: 'hydrogen', effort: 'high', context_tokens: 100000 };
  const api = new ApiClient(async (path, init) => {
    if (init.method === 'POST') writes.push(path);
    if (path === '/api/projects') return Response.json({ projects });
    if (path === '/api/design') return Response.json({ chats: [], projects });
    if (path.startsWith('/api/settings')) {
      return Response.json({
        roles: { reviewer: [selected] },
        design_model: selected,
        models: {
          codex: [{
            id: 'hydrogen',
            reasoning_efforts: ['low', 'medium', 'high'],
            service_tiers: [{ id: 'priority', name: 'Fast' }],
            context_tokens: 100000,
          }],
        },
      });
    }
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.base({
    sources: [{
      project: 'B',
      after: 0,
      current: true,
      snapshot: { providers: [{ id: 'codex', name: 'OpenAI', connected: true }] },
    }],
  });
  store.setVisible(true);
  return store;
}

function buildDetail(options: FixtureOptions): ChatRead {
  if (options.kind === 'new') return { phase: 'unread', fresh: false };
  const context = options.used === null ? {} : {
    context_model: 'codex/hydrogen',
    context_used: options.used,
    context_window: 100000,
    context_turn: 3,
  };
  return {
    phase: 'ready',
    fresh: true,
    data: {
      chat: {
        id: 7,
        project: 'B',
        title: 'Composer fixture',
        pending_choice: options.pendingChoice ? 9 : undefined,
        ...context,
      },
      turns: [],
      drafts: [],
    },
  };
}

function Fixture({ options }: { options: FixtureOptions }) {
  const target: Target = options.kind === 'new'
    ? { kind: 'new', project: 'B' }
    : { kind: 'chat', project: 'B', chat: 7 };
  const detail = buildDetail(options);
  const session = useSession(target, detail, true, options.kind === 'chat' ? 7 : undefined);
  return (
    <Theme theme={neutralTheme} mode={options.theme}>
      <div className="fixture-stage">
        <section className="workspace-pane chat-pane fixture-chat-pane" aria-label="Goal 대화">
          <div className="chat-thread" />
          <ChatSessionContext value={session}>
            <ComposerSession>
              <div className="chat-compose-seat"><ChatComposer /></div>
            </ComposerSession>
          </ChatSessionContext>
        </section>
      </div>
    </Theme>
  );
}

/** Static ComposerSession fixture mounted inside built neutral Theme with exact app CSS order. */
export async function mountComposerFixture() {
  const options = readOptions();
  document.documentElement.dataset.palette = options.theme;
  document.documentElement.dataset.scheme = options.theme;
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])),
  });
  const writes: string[] = [];
  Object.assign(window, { composerFixture: { writes } });
  const store = createFixtureStore(writes);
  const storage = createMemoryStorage();
  createRoot(document.getElementById('root')!).render(
    <ConsoleDataProvider store={store}>
      <ReloadBoundary reload={() => {}}>
        <ComposeStorageContext value={storage}>
          <ComposeProvider>
            <HeaderServices>
              <Fixture options={options} />
            </HeaderServices>
          </ComposeProvider>
        </ComposeStorageContext>
      </ReloadBoundary>
    </ConsoleDataProvider>,
  );
}
