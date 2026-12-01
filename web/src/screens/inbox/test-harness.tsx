import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { applyLanguage } from '../../app/language';
import { CurrentProjectContext } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { SourceSnapshot } from '../../data';
import { Requests } from '../../data/test-helpers';
import { HeaderServices } from '../../header/HeaderServices';
import { InboxScreen } from './InboxScreen';
import type { Notice } from './model';

export function fixture(a: readonly Notice[] = [], b: readonly Notice[] = [], home: SourceSnapshot = {}) {
  window.history.replaceState(null, '', '/inbox');
  applyLanguage({ langCode: 'ko', languages: [], t: (key, ...args) => key.replace(/\{(\d+)\}/g, (_, i: string) => String(args[Number(i)] ?? '')) });
  const requests = new Requests();
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const api = new ApiClient((path, init) => {
    if (path === '/api/projects') return Promise.resolve(new Response(JSON.stringify({ projects })));
    if (path === '/api/design') return Promise.resolve(new Response(JSON.stringify({ chats: [] })));
    return requests.fetch(path, init);
  });
  const store = new ConsoleStore(api);
  const seed = (project: string, snapshot: SourceSnapshot) => store.base({ sources: [{ project, current: project === 'A', after: 0,
    snapshot: { project: { name: project === 'A' ? 'Alpha' : 'Beta' }, engine: { setup_needed: [] }, providers: [{ connected: true }], ...snapshot } }] });
  seed('A', { inbox: a, ...home }); seed('B', { inbox: b }); store.setVisible(true);
  const view = render(<ConsoleDataProvider store={store}><CurrentProjectContext value="A"><HeaderServices>
    <InboxScreen />
  </HeaderServices></CurrentProjectContext></ConsoleDataProvider>);
  return { ...view, user: userEvent.setup(), store, requests, projects,
    rows: (source: string, inbox: readonly Notice[]) => act(() => store.rows({ source, inbox })),
    update: (source: string, snapshot: SourceSnapshot) => act(() => store.rows({ source, ...snapshot })),
    call: (path: string) => requests.calls.find(call => call.path === path)!,
  };
}
export const body = (call: Requests['calls'][number]) => JSON.parse(String(call.init.body));
