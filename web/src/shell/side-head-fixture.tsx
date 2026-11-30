import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../styles/tokens.css';
import '../styles/astryx-tokens.css';
import '../styles/base.css';
import { createRoot } from 'react-dom/client';
import { AstryxRoot } from '../app/AstryxRoot';
import { applyLanguage } from '../app/language';
import { CurrentProjectContext } from '../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import { HeaderServices } from '../header/HeaderServices';
import { Shell } from './Shell';
import { ShellServices } from './ShellServices';

/** Mounts the real Shell + SideNavigation over an in-page fixture for Chromium measurement. */
export async function mountSideHeadFixture() {
  localStorage.clear();
  window.history.replaceState(null, '', '/tasks');
  document.documentElement.dataset.palette = 'light';
  document.documentElement.dataset.scheme = 'light';
  document.documentElement.dataset.theme = 'light';
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
  const api = new ApiClient(async path => {
    if (path === '/api/projects') {
      return Response.json({
        projects: [
          { id: 'A', name: 'Alpha', prefix: 'AL' },
          { id: 'B', name: 'Beta', prefix: 'BT' },
        ],
      });
    }
    if (path === '/api/design') {
      return Response.json({
        projects: [
          { id: 'A', name: 'Alpha', prefix: 'AL' },
          { id: 'B', name: 'Beta', prefix: 'BT' },
        ],
        chats: [],
      });
    }
    if (path === '/api/quotas') return Response.json([]);
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [
      {
        project: 'A',
        current: true,
        after: 1,
        snapshot: {
          project: { id: 'A', name: 'Alpha', prefix: 'AL' },
          goals: [
            { id: 'G-1', seq: 1, title: 'Alpha active goal', status: 'running', done: 1, total: 3 },
            { id: 'G-4', seq: 4, title: 'Alpha blocked goal', status: 'blocked', done: 0, total: 1 },
          ],
          tasks: [{ id: 'T-1', goal: 'G-4', title: 'Blocked task', status: 'blocked', human_questions: [{ seq: 1 }] }],
          inbox: [
            { kind: 'failure_choice', goal: 'G-2', key: 'f1' },
            { kind: 'failure_choice', goal: 'G-3', key: 'f2' },
          ],
          counts: { running: 2, blocked: 1, pending: 0, done: 0 },
          design_unread: { '1': 3 },
          design_choices: [1],
        },
      },
      {
        project: 'B',
        after: 1,
        snapshot: {
          project: { id: 'B', name: 'Beta', prefix: 'BT' },
          goals: [{ id: 'G-2', seq: 2, title: 'Beta active goal', status: 'running', done: 0, total: 2 }],
          tasks: [],
          counts: { running: 0, blocked: 0, pending: 0, done: 0 },
        },
      },
    ],
  });
  createRoot(document.getElementById('root')!).render(
    <AstryxRoot>
      <ConsoleDataProvider store={store}>
        <CurrentProjectContext value="A">
          <ShellServices>
            <HeaderServices>
              <Shell>
                <main><h1>Task</h1></main>
              </Shell>
            </HeaderServices>
          </ShellServices>
        </CurrentProjectContext>
      </ConsoleDataProvider>
    </AstryxRoot>,
  );
}
