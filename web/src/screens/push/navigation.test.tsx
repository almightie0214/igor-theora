import { StrictMode, useEffect } from 'react';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { useAddress, useNavigate } from '../../app/navigation';
import type { ScreenProps } from '../../app/route';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { CreateComparison } from '../compare/CreateComparison';
import { deferred } from '../../data/test-helpers';
import { useReload } from '../../header/ReloadBoundary';
import { fixture } from './test-helpers';

const source = 'a'.repeat(64), chat = `/design/17?source=${source}`;
function send(target: EventTarget, data: unknown) {
  return act(async () => { target.dispatchEvent(new MessageEvent('message', { data })); });
}
function Probe({ settle }: { settle?: () => Promise<void> }) {
  const address = useAddress(), navigate = useNavigate(), { register } = useReload();
  useEffect(() => settle ? register({ settle, dirty: () => false }) : undefined, [register, settle]);
  return <><output aria-label="address">{address.path}</output><a href="/tasks" onClick={event => {
    event.preventDefault(); navigate('/tasks');
  }}>Board</a></>;
}
afterEach(() => window.history.replaceState(null, '', '/'));

it('receives before settings are visited, stays alive across navigation, deduplicates and detaches', async () => {
  const f = fixture(); window.history.replaceState(null, '', '/tasks');
  const view = render(<StrictMode>{f.tree(<Probe />)}</StrictMode>);
  const count = window.history.length;
  await send(f.messages, { type: 'theora-open', url: chat });
  expect(location.pathname).toBe('/design/17'); expect(window.history.length).toBe(count + 1);
  expect(new URLSearchParams(location.search).get('source')).toBe(source);
  await send(f.messages, { type: 'theora-open', url: location.origin + chat + '&project=B' });
  expect(window.history.length).toBe(count + 1);
  await send(f.messages, { type: 'theora-open', url: chat.replace('/17?', '/18?') });
  expect(window.history.length).toBe(count + 2);
  await send(f.messages, { type: 'theora-open', url: chat.replace(source, 'b'.repeat(64)) });
  expect(window.history.length).toBe(count + 3);
  await userEvent.setup().click(screen.getByRole('link', { name: 'Board' }));
  await send(f.messages, { type: 'theora-open', url: '/design' });
  expect(location.pathname).toBe('/design'); expect(f.state.registered).toBe(0); expect(f.state.permissions).toBe(0);
  const detached = location.href; view.unmount();
  await send(f.messages, { type: 'theora-open', url: chat }); expect(location.href).toBe(detached);
});

it.each([
  null, {}, { type: 'unknown', url: '/design' }, { type: 'theora-open', url: 17 },
  ...['https://foreign.invalid' + chat, '/api/projects', 'http://[', '/design/0', '/settings/unknown', '/unknown'].map(url => ({ type: 'theora-open', url })),
])('ignores invalid worker message %j', async message => {
  const f = fixture(); window.history.replaceState(null, '', '/tasks');
  render(f.tree(<Probe />)); const count = history.length, previous = location.href;
  await send(f.messages, message);
  expect(location.href).toBe(previous); expect(history.length).toBe(count);
});

it('waits for pending settings work and only applies the newest click', async () => {
  const f = fixture(), pending = deferred<void>();
  const settle = () => pending.promise;
  render(f.tree(<Probe settle={settle} />));
  const before = location.href;
  await send(f.messages, { type: 'theora-open', url: chat });
  await send(f.messages, { type: 'theora-open', url: chat.replace('/17?', '/18?') });
  expect(location.href).toBe(before);
  await act(async () => pending.resolve()); expect(location.pathname).toBe('/design/18');
});

it('retains the destination as a retry link if pending work rejects', async () => {
  const f = fixture(); window.history.replaceState(null, '', '/tasks');
  render(f.tree(<Probe settle={async () => { throw new Error('save refused'); }} />));
  await send(f.messages, { type: 'theora-open', url: chat });
  expect(location.pathname).toBe('/tasks');
  expect(await screen.findByText('save refused')).toBeTruthy();
  expect(screen.getByRole('link', { name: '다시 시도' }).getAttribute('href')).toBe(chat);
});

it('does not override a newer manual navigation while settings are settling', async () => {
  const f = fixture(), pending = deferred<void>();
  window.history.replaceState(null, '', '/settings/notify');
  render(f.tree(<Probe settle={() => pending.promise} />));
  await send(f.messages, { type: 'theora-open', url: chat });
  await userEvent.setup().click(screen.getByRole('link', { name: 'Board' }));
  await act(async () => pending.resolve()); expect(location.pathname).toBe('/tasks');
});

it('discards pending navigation when the receiving service unmounts', async () => {
  const f = fixture(), pending = deferred<void>();
  const view = render(f.tree(<Probe settle={() => pending.promise} />));
  const before = location.href;
  await send(f.messages, { type: 'theora-open', url: chat }); view.unmount();
  await act(async () => pending.resolve()); expect(location.href).toBe(before);
});

function Screen({ address }: ScreenProps) {
  return <main><h1>{address.path}</h1></main>;
}
function ComparisonScreen() {
  return <main><h1>/compare</h1><CreateComparison project="A" titles={[]} /></main>;
}
it('opens a notification from a real dirty comparison form and retains its draft on Back', async () => {
  const f = fixture(); window.history.replaceState(null, '', '/compare');
  const store = new ConsoleStore(new ApiClient(async path => Response.json(path.startsWith('/api/compare/candidates')
    ? { rows: [], total: 0, without_tools: [] } : { models: {} })));
  const original = Object.getOwnPropertyDescriptor(navigator, 'serviceWorker');
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: f.messages });
  try {
    const view = render(<ConsoleDataProvider store={store}><RoutedApp routes={[
      { name: 'compare', paths: ['/compare'], Screen: ComparisonScreen },
      { name: 'design', paths: ['/design', /^\/design\/[1-9]\d*$/], Screen },
    ]} /></ConsoleDataProvider>);
    const shell = screen.getByRole('banner'), user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: '비교 만들기' }));
    const dialog = await screen.findByRole('dialog', { name: '비교 만들기' });
    const title = within(dialog).getByRole('textbox', { name: '제목' }) as HTMLInputElement;
    await user.clear(title); await user.type(title, 'unsent-comparison');
    const draft = within(dialog).getAllByRole('textbox', { name: '계약 폴더 (선택)' })[0] as HTMLInputElement;
    await user.type(draft, 'unsent/contracts');
    await send(f.messages, { type: 'theora-open', url: chat });
    expect(screen.getByRole('heading', { name: '/design/17' })).toBeTruthy(); expect(screen.getByRole('banner')).toBe(shell);
    await act(async () => {
      const popped = new Promise(resolve => window.addEventListener('popstate', resolve, { once: true }));
      history.back(); await popped;
    });
    await screen.findByRole('dialog', { name: '비교 만들기' });
    await waitFor(() => expect(draft.value).toBe('unsent/contracts'));
    expect(within(screen.getByRole('dialog')).getByRole('textbox', { name: '제목' })).toBe(title);
    expect(title.value).toBe('unsent-comparison');
    view.unmount();
  } finally {
    if (original) Object.defineProperty(navigator, 'serviceWorker', original);
    else Reflect.deleteProperty(navigator, 'serviceWorker');
  }
});
