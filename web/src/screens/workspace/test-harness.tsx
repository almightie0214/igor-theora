import type { ReactNode } from 'react';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { Fetch, SourceSnapshot } from '../../data';
import { CurrentProjectContext } from '../../app/navigation';
import { Requests } from '../../data/test-helpers';
import { WorkspaceSummaryProvider } from './summary';
import type { ReadState, WorkspaceInput } from './types';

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
  function Wrapper({ children }: { children: ReactNode }) {
    return <ConsoleDataProvider store={store}><CurrentProjectContext value="A">{children}</CurrentProjectContext></ConsoleDataProvider>;
  }
  function SummaryWrapper({ children }: { children: ReactNode }) {
    return <Wrapper><WorkspaceSummaryProvider projects={[{ id: 'A' }, { id: 'B' }]}>{children}</WorkspaceSummaryProvider></Wrapper>;
  }
  return { store, requests, seed, Wrapper, SummaryWrapper };
}
