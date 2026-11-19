import type { ComponentType } from 'react';
import type { Address } from './address';

export type ScreenProps = { address: Address };

/** Default export of each screens/<name>/route.tsx. */
export type Route = {
  name: string;
  paths: readonly (string | RegExp)[];
  when?: (address: Address) => boolean;
  Screen: ComponentType<ScreenProps>;
};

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
