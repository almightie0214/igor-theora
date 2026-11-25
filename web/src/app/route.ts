import { createElement, lazy } from 'react';
import type { ComponentType, LazyExoticComponent } from 'react';
import type { Address } from './address';

export type ScreenProps = { address: Address };

/** Default export of each screens/<name>/route.tsx. */
export type Route = {
  name: string;
  paths: readonly (string | RegExp)[];
  when?: (address: Address) => boolean;
  Screen: ComponentType<ScreenProps>;
  preload?: () => Promise<void>;
};

export class ScreenLoadError extends Error {
  readonly cause: unknown;
  readonly reset: () => void;
  constructor(cause: unknown, reset: () => void) {
    super(cause instanceof Error ? cause.message : String(cause));
    this.name = 'ScreenLoadError';
    this.cause = cause;
    this.reset = reset;
  }
}

/** Renders preloaded screens synchronously without Suspense, suspends only while
 * unloaded, and clears rejected loads so later visits retry. */
export function lazyScreen(load: () => Promise<ComponentType<ScreenProps>>): Pick<Route, 'Screen' | 'preload'> {
  let loaded: ComponentType<ScreenProps> | undefined;
  let pending: Promise<ComponentType<ScreenProps>> | undefined;
  let Lazy: LazyExoticComponent<ComponentType<ScreenProps>> | undefined;
  const resetLazy = () => { Lazy = undefined; };

  function start(): Promise<ComponentType<ScreenProps>> {
    if (loaded) return Promise.resolve(loaded);
    if (!pending) {
      const current = load().then(
        Component => {
          loaded = Component;
          if (pending === current) pending = undefined;
          return Component;
        },
        cause => {
          if (pending === current) pending = undefined;
          throw new ScreenLoadError(cause, resetLazy);
        },
      );
      pending = current;
    }
    return pending;
  }

  function preload(): Promise<void> {
    if (loaded) return Promise.resolve();
    return start().then(() => undefined, () => undefined);
  }

  function Screen(props: ScreenProps) {
    if (loaded) return createElement(loaded, props);
    if (!Lazy) Lazy = lazy(() => start().then(Component => ({ default: Component })));
    return createElement(Lazy, props);
  }

  return { Screen, preload };
}

function ownsPath(path: string, pattern: string | RegExp): boolean {
  return typeof pattern === 'string' ? path === pattern : path.search(pattern) >= 0;
}

export function createRouter(routes: readonly Route[]) {
  const names = new Set<string>();
  for (const route of routes) {
    if (names.has(route.name)) throw new Error(`Route already registered: ${route.name}`);
    names.add(route.name);
  }
  return (address: Address): Route | undefined => {
    const { path } = address;
    if (path === undefined) return;
    const matches = routes.filter(route => route.paths.some(pattern => ownsPath(path, pattern))
      && (route.when?.(address) ?? true));
    if (matches.length > 1) throw new Error(`Ambiguous route ${path}: ${matches.map(route => route.name).join(', ')}`);
    return matches[0];
  };
}
