import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ComponentType } from 'react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import { deferred } from '../data/test-helpers';
import { appRoutes } from './App';
import { readAddress } from './address';
import { applyLanguage } from './language';
import { followInternalLink } from './navigation';
import { createRouter, lazyScreen } from './route';
import type { Route, ScreenProps } from './route';
import { RoutedApp } from './RoutedApp';

let restoreIdle: (() => void) | undefined;

function installIdleQueue() {
  const originalRequest = window.requestIdleCallback;
  const originalCancel = window.cancelIdleCallback;
  const queue = new Map<number, IdleRequestCallback>();
  let nextId = 1;
  window.requestIdleCallback = (cb: IdleRequestCallback) => {
    const id = nextId++;
    queue.set(id, cb);
    return id;
  };
  window.cancelIdleCallback = (id: number) => {
    queue.delete(id);
  };
  restoreIdle = () => {
    window.requestIdleCallback = originalRequest;
    window.cancelIdleCallback = originalCancel;
  };
  return {
    pendingCount: () => queue.size,
    flush: async () => {
      const callbacks = [...queue.values()];
      queue.clear();
      await act(async () => {
        for (const cb of callbacks) cb({ didTimeout: false, timeRemaining: () => 50 });
        await Promise.resolve();
      });
    },
  };
}

function go(path: string) {
  window.history.pushState({}, '', path);
  window.dispatchEvent(new PopStateEvent('popstate'));
}

function seedBase(store: ConsoleStore, uiPage: string, uiStyle = 'style-1') {
  store.base({
    sources: [{
      project: 'A',
      current: true,
      after: 1,
      snapshot: {
        project: { id: 'A', name: 'Alpha' },
        engine: { ui_revision: uiPage, ui_page: uiPage, ui_style: uiStyle },
      },
    }],
  });
}

beforeEach(() => {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }], t: id => id });
  localStorage.clear();
  window.history.replaceState(null, '', '/');
});

afterEach(() => {
  restoreIdle?.();
  restoreIdle = undefined;
  window.history.replaceState(null, '', '/');
  localStorage.clear();
});

describe('registered screen router table', () => {
  const match = createRouter(appRoutes);

  it.each([
    ['/', 'workspace'],
    ['/?project=A', 'workspace'],
    ['/?view=status', 'board'],
    ['/?view=goals', 'board'],
    ['/?view=graph', 'graph'],
    ['/tasks', 'board'],
    ['/tasks?view=goals', 'board'],
    ['/tasks?view=graph', 'graph'],
    ['/design', 'workspace'],
    ['/design/42', 'workspace'],
    ['/goal/G-1', 'workspace'],
    ['/task/G-1/T-1', 'workspace'],
    ['/done', 'done'],
    ['/decisions', 'decisions'],
    ['/projects', 'projects'],
    ['/usage', 'usage'],
    ['/usage-view?by=goal', 'usage'],
    ['/compare', 'compare'],
    ['/compare/report/G-1', 'compare'],
    ['/inbox', 'inbox'],
    ['/settings', 'settings'],
    ['/settings/accounts', 'settings'],
    ['/settings/roles', 'settings'],
    ['/settings/execution', 'settings'],
    ['/settings/mcp', 'settings'],
    ['/settings/chat', 'settings'],
    ['/settings/notify', 'settings'],
    ['/settings/theme', 'settings'],
    ['/settings/gestures', 'settings'],
    ['/unknown', undefined],
    ['/design/0', undefined],
    ['/settings/unknown', 'settings'],
    ['/settings/', undefined],
    ['/settings/unknown/extra', undefined],
    ['/settings-other', undefined],
  ] as const)('matches %s to %s', (path, expected) => {
    const address = readAddress(new URL(path, 'http://localhost'));
    expect(match(address)?.name).toBe(expected);
  });

  it('registers preload hooks on every screen route', () => {
    expect(appRoutes.length).toBeGreaterThanOrEqual(10);
    for (const route of appRoutes) {
      expect(typeof route.preload).toBe('function');
    }
  });
});

describe('lazy screen loading and idle preloading', () => {
  it('renders preloaded screens in the same commit without loading fallback and suspends unloaded screens', async () => {
    const idle = installIdleQueue();
    const alphaLoad = deferred<ComponentType<ScreenProps>>();
    const betaLoad = deferred<ComponentType<ScreenProps>>();
    const gammaLoad = deferred<ComponentType<ScreenProps>>();
    let betaCalls = 0;

    const routes: readonly Route[] = [
      { name: 'alpha', paths: ['/alpha'], ...lazyScreen(() => alphaLoad.promise) },
      { name: 'beta', paths: ['/beta'], ...lazyScreen(() => { betaCalls++; return betaLoad.promise; }) },
      { name: 'gamma', paths: ['/gamma'], ...lazyScreen(() => gammaLoad.promise) },
    ];
    window.history.replaceState(null, '', '/alpha');
    const store = new ConsoleStore(new ApiClient(async () => Response.json({ projects: [] })));
    seedBase(store, 'page-1');
    const { container } = render(<ConsoleDataProvider store={store}><RoutedApp routes={routes} /></ConsoleDataProvider>);

    // Initial screen is still loading; idle preload has not been scheduled yet.
    expect(within(container.querySelector<HTMLElement>('.shell-stage')!).getByRole('status').textContent).toBe('불러오는 중');
    expect(idle.pendingCount()).toBe(0);
    expect(betaCalls).toBe(0);

    await act(async () => {
      alphaLoad.resolve(() => <main><h1>Alpha loaded</h1></main>);
      await alphaLoad.promise;
    });
    expect(screen.getByRole('heading', { name: 'Alpha loaded' })).toBeTruthy();
    expect(idle.pendingCount()).toBe(1);

    // Navigating to an unloaded screen before idle preload suspends with loading status.
    act(() => go('/gamma'));
    expect(within(container.querySelector<HTMLElement>('.shell-stage')!).getByRole('status').textContent).toBe('불러오는 중');
    await act(async () => {
      gammaLoad.resolve(() => <main><h1>Gamma loaded</h1></main>);
      await gammaLoad.promise;
    });
    expect(screen.getByRole('heading', { name: 'Gamma loaded' })).toBeTruthy();

    // Idle preload loads remaining screens in the background.
    await idle.flush();
    expect(betaCalls).toBe(1);
    await act(async () => {
      betaLoad.resolve(() => <main><h1>Beta loaded</h1></main>);
      await betaLoad.promise;
    });

    // Navigating to a preloaded screen renders in the same commit with zero loading fallback.
    const stage = container.querySelector<HTMLElement>('.shell-stage')!;
    let sawLoading = false;
    const observer = new MutationObserver(() => {
      if (stage.textContent?.includes('불러오는 중')) sawLoading = true;
    });
    observer.observe(stage, { childList: true, subtree: true, characterData: true });
    try {
      act(() => go('/beta'));
      expect(screen.getByRole('heading', { name: 'Beta loaded' })).toBeTruthy();
      expect(within(stage).queryByText('불러오는 중')).toBeNull();
      expect(sawLoading).toBe(false);
    } finally {
      observer.disconnect();
    }
  });

  it('retries failed idle preloads on first visit and recovers failed visits on revisit', async () => {
    const idle = installIdleQueue();
    let deltaAttempts = 0;
    let flakyAttempts = 0;

    const routes: readonly Route[] = [
      { name: 'home', paths: ['/'], Screen: () => <main><h1>Home</h1></main> },
      {
        name: 'delta',
        paths: ['/delta'],
        ...lazyScreen(async () => {
          deltaAttempts++;
          if (deltaAttempts === 1) throw new Error('preload network blip');
          return () => <main><h1>Delta recovered</h1></main>;
        }),
      },
      {
        name: 'flaky',
        paths: ['/flaky'],
        ...lazyScreen(async () => {
          flakyAttempts++;
          if (flakyAttempts <= 2) throw new Error('chunk temporary failure');
          return () => <main><h1>Flaky recovered</h1></main>;
        }),
      },
    ];
    const store = new ConsoleStore(new ApiClient(async () => Response.json({ projects: [], engines: { A: { ui_page: 'page-1' } } })));
    seedBase(store, 'page-1');
    render(<ConsoleDataProvider store={store}><RoutedApp routes={routes} /></ConsoleDataProvider>, { onCaughtError: () => {} });
    expect(screen.getByRole('heading', { name: 'Home' })).toBeTruthy();

    // First attempt fails during idle preload; first visit retries and succeeds.
    await idle.flush();
    expect(deltaAttempts).toBe(1);
    act(() => go('/delta'));
    await screen.findByRole('heading', { name: 'Delta recovered' });
    expect(deltaAttempts).toBe(2);

    // Visit failure shows slot error; leaving and returning retries and succeeds.
    act(() => go('/flaky'));
    await screen.findByRole('alert');
    expect(flakyAttempts).toBe(2);
    act(() => go('/'));
    expect(screen.getByRole('heading', { name: 'Home' })).toBeTruthy();
    act(() => go('/flaky'));
    await screen.findByRole('heading', { name: 'Flaky recovered' });
    expect(flakyAttempts).toBe(3);
  });
});

describe('chunk failure recovery and ui_page reload coordination', () => {
  it('keeps slot error and drafts after declined ui_page reload, and routes recovery link through ReloadBoundary', async () => {
    installIdleQueue();
    const user = userEvent.setup();
    let reloads = 0;
    let projectReads = 0;

    function HomeWithDraft() {
      return <main><h1>Home</h1><textarea aria-label="draft" /></main>;
    }
    const routes: readonly Route[] = [
      { name: 'home', paths: ['/'], Screen: HomeWithDraft },
      { name: 'broken', paths: ['/broken'], ...lazyScreen(() => Promise.reject(new Error('404 old chunk'))) },
    ];
    const store = new ConsoleStore(new ApiClient(async path => {
      if (path === '/api/projects') {
        projectReads++;
        return Response.json({ projects: [{ id: 'A', name: 'Alpha' }], engines: { A: { ui_page: 'page-2' } } });
      }
      return Response.json({});
    }));
    store.setVisible(true);
    seedBase(store, 'page-1');

    render(
      <ConsoleDataProvider store={store}><RoutedApp routes={routes} reload={() => { reloads++; }} /></ConsoleDataProvider>,
      { onCaughtError: () => {} },
    );
    const field = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'draft' });
    await user.type(field, 'unsaved text');

    // Server updates ui_page to page-2; user declines reload.
    act(() => seedBase(store, 'page-2'));
    await screen.findByRole('dialog', { name: '새로고침' });
    await user.click(screen.getByRole('button', { name: '취소' }));
    expect(reloads).toBe(0);
    const readsAfterDecline = projectReads;

    // Visiting an unloaded stale chunk keeps slot error without re-prompting or probing /api/projects.
    act(() => go('/broken'));
    await screen.findByRole('alert');
    expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
    expect(projectReads).toBe(readsAfterDecline);
    expect(reloads).toBe(0);

    // Other screens and their drafts remain intact when returning.
    act(() => go('/'));
    expect(screen.getByRole('textbox', { name: 'draft' })).toBe(field);
    expect(field.value).toBe('unsaved text');

    // Clicking the slot recovery link invokes ReloadBoundary draft protection instead of SPA navigation.
    act(() => go('/broken'));
    const link = await screen.findByRole('link', { name: '새로고침' });
    expect(link.getAttribute('href')).toBe(window.location.href);
    await user.click(link);
    await screen.findByRole('dialog', { name: '새로고침' });
    await user.click(screen.getByRole('button', { name: '취소' }));
    expect(reloads).toBe(0);
    await user.click(link);
    await screen.findByRole('dialog', { name: '새로고침' });
    await user.click(screen.getByRole('button', { name: '새로고침' }));
    await waitFor(() => expect(reloads).toBe(1));
  });
});

describe('chunk failure server version probe and recovery link', () => {
  it.each(['same-version', 'offline'] as const)('keeps slot error without reloading on %s transient chunk failure', async mode => {
    installIdleQueue();
    let reloads = 0;
    let probes = 0;
    const routes: readonly Route[] = [
      { name: 'home', paths: ['/'], Screen: () => <main><h1>Home</h1></main> },
      { name: 'broken', paths: ['/broken'], ...lazyScreen(() => Promise.reject(new Error('network error'))) },
    ];
    const store = new ConsoleStore(new ApiClient(async path => {
      if (path === '/api/projects') {
        probes++;
        if (mode === 'offline') throw new Error('connection refused');
        return Response.json({ projects: [{ id: 'A', name: 'Alpha' }], engines: { A: { ui_page: 'page-1' } } });
      }
      return Response.json({});
    }));
    seedBase(store, 'page-1');

    render(
      <ConsoleDataProvider store={store}><RoutedApp routes={routes} reload={() => { reloads++; }} /></ConsoleDataProvider>,
      { onCaughtError: () => {} },
    );
    const probesBefore = probes;
    act(() => go('/broken'));
    await screen.findByRole('alert');
    await waitFor(() => expect(probes).toBeGreaterThan(probesBefore));
    expect(reloads).toBe(0);
    expect(screen.queryByRole('dialog')).toBeNull();
    act(() => go('/'));
    expect(screen.getByRole('heading', { name: 'Home' })).toBeTruthy();
  });

  it('probes actual server ui_page before SSE base arrives and does not re-prompt when the same base follows', async () => {
    installIdleQueue();
    const user = userEvent.setup();
    let reloads = 0;
    const routes: readonly Route[] = [
      { name: 'home', paths: ['/'], Screen: () => <main><h1>Home</h1><textarea aria-label="draft" /></main> },
      { name: 'broken', paths: ['/broken'], ...lazyScreen(() => Promise.reject(new Error('404 chunk'))) },
    ];
    const store = new ConsoleStore(new ApiClient(async path => {
      if (path === '/api/projects') {
        return Response.json({ projects: [{ id: 'A', name: 'Alpha' }], engines: { A: { ui_page: 'page-2' } } });
      }
      return Response.json({});
    }));
    seedBase(store, 'page-1');

    render(
      <ConsoleDataProvider store={store}><RoutedApp routes={routes} reload={() => { reloads++; }} /></ConsoleDataProvider>,
      { onCaughtError: () => {} },
    );
    await user.type(screen.getByRole('textbox', { name: 'draft' }), 'draft');

    // Before SSE delivers page-2, chunk load fails and probes /api/projects -> detects real page-2.
    act(() => go('/broken'));
    await screen.findByRole('dialog', { name: '새로고침' });
    await user.click(screen.getByRole('button', { name: '취소' }));
    expect(reloads).toBe(0);

    // Subsequent SSE base with the same real page-2 does not prompt a second time.
    act(() => seedBase(store, 'page-2'));
    expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();

    // A genuinely newer page-3 still prompts.
    act(() => seedBase(store, 'page-3'));
    await screen.findByRole('dialog', { name: '새로고침' });
  });

  it('does not hijack data-document-reload recovery links in followInternalLink', () => {
    const match = createRouter([{ name: 'home', paths: ['/'], Screen: () => <main /> }]);
    const link = document.createElement('a');
    link.href = `${window.location.origin}/`;
    link.setAttribute('data-document-reload', '');
    document.body.appendChild(link);
    let prevented = false;
    const listener = (event: MouseEvent) => {
      followInternalLink(event, match, '');
      prevented = event.defaultPrevented;
    };
    document.addEventListener('click', listener);
    try {
      fireEvent.click(link);
      expect(prevented).toBe(false);
    } finally {
      document.removeEventListener('click', listener);
      link.remove();
    }
  });
});
