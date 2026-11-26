import { render } from '@testing-library/react';
import { ConsoleDataProvider, ConsoleStore, ApiClient } from '../../data';
import type { Fetch } from '../../data';
import { base } from '../../data/test-helpers';
import { CurrentProjectContext } from '../../app/navigation';
import { RoutedApp } from '../../app/RoutedApp';
import { SettingsScreen } from '../settings/SettingsScreen';
import { language } from '../settings/test-helpers';
import type { SettingsData } from '../settings/types';
import sections from './settings';
import { emptyProfile } from './types';
import type { AssistantProfile } from './types';
import type { SettingsSection } from '../settings/contract';
import type { ReactNode } from 'react';

export function mountTurn(children: ReactNode, fetcher: Fetch) {
  language();
  const store = new ConsoleStore(new ApiClient(fetcher));
  const view = render(<ConsoleDataProvider store={store}>{children}</ConsoleDataProvider>);
  return { store, ...view, update: (next: ReactNode) => view.rerender(<ConsoleDataProvider store={store}>{next}</ConsoleDataProvider>) };
}
export function mountAssistant(tab = 'chat', servers = [{ name: 'github', kind: 'url', tools: ['create__issue'], state: 'connected', tool_count: 1 }], assistant: AssistantProfile = emptyProfile, extraSections: readonly SettingsSection[] = []) {
  language(); window.history.replaceState({}, '', `/settings/${tab}`);
  const state = { data: { revision: 'r0', assistant: structuredClone(assistant) } as SettingsData,
    read: null as Promise<Response> | null, post: null as Promise<Response> | null, mcpRead: null as Promise<Response> | null, status: 200, mcpStatus: 200 };
  const calls: { path: string; method: string; body: Record<string, unknown> | Blob }[] = [];
  const mcpSignals: (AbortSignal | null | undefined)[] = [];
  const api = new ApiClient(async (path, init) => {
    const method = init.method ?? 'GET';
    const body = init.body instanceof Blob ? init.body : init.body ? JSON.parse(String(init.body)) as Record<string, unknown> : {};
    calls.push({ path, method, body });
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (path === '/api/mcp') { mcpSignals.push(init.signal); return state.mcpRead ?? Response.json({ servers }, { status: state.mcpStatus }); }
    if (path.startsWith('/api/settings')) return state.read ?? Response.json(state.data);
    if (method !== 'POST') return Response.json({});
    if (state.post) return state.post;
    if (state.status !== 200) return Response.json({ error: 'save refused' }, { status: state.status });
    if (path === '/settings/assistant' && !(body instanceof Blob)) {
      const current = state.data.assistant as AssistantProfile;
      state.data.assistant = { ...current, name: String(body.name ?? '').trim(), mode: body.mode as AssistantProfile['mode'], folders: body.folders as string[], detect_threshold: Number(body.detect_threshold) };
    }
    const before = state.data.revision; state.data.revision += 'x';
    return Response.json({ saved: true, previous_revision: before, revision: state.data.revision, warnings: [] });
  });
  const store = new ConsoleStore(api), initial = base('A');
  initial.sources[0].snapshot = { engine: { state: 'stopped' } }; store.base(initial); store.setVisible(true);
  const view = render(<ConsoleDataProvider store={store}><CurrentProjectContext value="A"><RoutedApp routes={[
    { name: 'settings', paths: [/^\/settings/], Screen: props => <SettingsScreen {...props} sections={[...sections, ...extraSections]} /> },
  ]} /></CurrentProjectContext></ConsoleDataProvider>);
  return { ...view, store, state, calls, mcpSignals };
}
