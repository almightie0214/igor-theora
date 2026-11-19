import { act, render, screen, waitFor } from '@testing-library/react';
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
export async function openRetro(f: ReturnType<typeof fixture>, settings: object, project = 'Beta') {
  await f.user.click(await screen.findByRole('button', { name: new RegExp(`${project} 자가개선`) }));
  await waitFor(() => { if (!f.call('/api/settings')) throw new Error('settings not requested'); });
  await act(async () => f.call('/api/settings').reply(settings));
  return screen.getByRole('dialog', { name: '설계 상담 시작' });
}
export const retro: Notice = { kind: 'retro', key: 'retro', id: 'same-card', title: 'Card', text: 'Description' };
export const settings = {
  roles: { reviewer: [{ provider: 'codex', model: 'A', effort: 'xhigh', service_tier: 'priority', context_tokens: 99999 }],
    implementer: [{ provider: 'claude', model: 'B', effort: 'xhigh' }] },
  models_shown: ['claude:B', 'claude:C'], models: { codex: [{ id: 'A', reasoning_efforts: ['low', 'high', 'xhigh'] }],
    claude: [{ id: 'B', reasoning_efforts: ['low', 'high'] }, { id: 'C', reasoning_efforts: ['low', 'high'] }] },
};
export const body = (call: Requests['calls'][number]) => JSON.parse(String(call.init.body));
