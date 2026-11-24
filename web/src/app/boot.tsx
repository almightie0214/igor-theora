import { createRoot } from 'react-dom/client';
import type { ReactNode } from 'react';
import { ApiClient, ConsoleDataProvider, ConsoleEvents, ConsoleStore } from '../data';
import type { EventFactory, Fetch, Visibility } from '../data';
import { ScreenError } from './ErrorBoundary';
import { loadLanguage } from './language';
import { startTheme } from './theme';

export type BootOptions = {
  container: HTMLElement;
  app: ReactNode;
  load?: () => Promise<void>;
  createEventSource?: EventFactory;
  visibility?: Visibility;
  fetch?: Fetch;
  onError?: (error: unknown) => void;
};

/** Opens SSE before the language module and first render so boot requests overlap. */
export function bootConsole({
  container,
  app,
  load = loadLanguage,
  createEventSource,
  visibility,
  fetch,
  onError = error => console.error(error),
}: BootOptions) {
  const root = createRoot(container);
  const store = new ConsoleStore(fetch ? new ApiClient(fetch) : undefined);
  const events = new ConsoleEvents(store, createEventSource, visibility);
  startTheme();
  let closeEvents: (() => void) | undefined = events.start();
  const stopEvents = () => { closeEvents?.(); closeEvents = undefined; };
  let stopped = false;
  const ready = load().then(
    () => {
      if (stopped) return;
      root.render(<ConsoleDataProvider store={store} events={events}>{app}</ConsoleDataProvider>);
    },
    error => {
      stopEvents();
      if (stopped) return;
      onError(error);
      root.render(<ScreenError />);
    },
  );
  return {
    store,
    events,
    ready,
    stop: () => {
      stopped = true;
      stopEvents();
      root.unmount();
    },
  };
}
