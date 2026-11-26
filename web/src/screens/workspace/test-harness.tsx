import type { ReactNode } from 'react';
import { afterAll, beforeAll } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { Fetch, SourceSnapshot } from '../../data';
import { CurrentProjectContext } from '../../app/navigation';
import { Requests } from '../../data/test-helpers';
import { WorkspaceSummaryProvider } from './summary';
import type { ReadState, WorkspaceInput } from './types';
import { ReloadBoundary } from '../../header/ReloadBoundary';
import { ShellMarkdownLinks } from '../../shell/ShellServices';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { ComposeProvider } from '../chat/compose/ComposeProvider';
import { ComposeStorageContext } from '../chat/compose/storage';
import type { ComposeStorage, Draft } from '../chat/compose/storage';

// happy-dom initializes each native MediaQueryList listener to false instead of
// its current match. Initialize that browser boundary when a retained area subscribes.
const matchMedia = window.matchMedia;
beforeAll(() => { window.matchMedia = query => {
  const media = matchMedia.call(window, query), listen = media.addEventListener.bind(media);
  media.addEventListener = ((...args: Parameters<typeof listen>) => {
    listen(...args); window.dispatchEvent(new Event('resize'));
  }) as typeof media.addEventListener;
  return media;
}; });
afterAll(() => { window.matchMedia = matchMedia; });

export const ready = <T,>(data: T): ReadState<T> => ({ phase: 'ready', fresh: true, data });
export function modelInput(): WorkspaceInput {
  return { projects: [{ id: 'A' }, { id: 'B' }], sources: { A: { goals: [], tasks: [] }, B: { goals: [], tasks: [] } },
    chats: ready({ chats: [], projects: [{ id: 'A' }, { id: 'B' }] }), finished: {}, visible: true };
}
/** Real store, ApiClient and context; only the transport is replaced. */
export function readFixture(fetcher?: Fetch) {
  const requests = new Requests();
  const store = new ConsoleStore(new ApiClient(fetcher ?? requests.fetch));
  const seed = (project: string, snapshot: SourceSnapshot = {}) => store.base({ sources: [{ project, current: project === 'A', after: 1,
    snapshot: { goals: [], tasks: [], inbox: [], finished: { rev: 'empty', goals: 0 }, ...snapshot } }] });
  seed('A'); seed('B'); store.setVisible(true);
  const drafts = new Map<string, Draft>();
  const storage: ComposeStorage = { async load(key) { return drafts.get(key); }, async save(key, value) { drafts.set(key, value); } };
  function Wrapper({ children }: { children: ReactNode }) {
    return <ConsoleDataProvider store={store}><CurrentProjectContext value="A"><ShellMarkdownLinks><ReloadBoundary>
      <ComposeStorageContext value={storage}><ComposeProvider><ExecutionProvider>{children}</ExecutionProvider></ComposeProvider></ComposeStorageContext>
    </ReloadBoundary></ShellMarkdownLinks></CurrentProjectContext></ConsoleDataProvider>;
  }
  function SummaryWrapper({ children }: { children: ReactNode }) {
    return <Wrapper><WorkspaceSummaryProvider projects={[{ id: 'A' }, { id: 'B' }]}>{children}</WorkspaceSummaryProvider></Wrapper>;
  }
  return { store, requests, seed, Wrapper, SummaryWrapper };
}
