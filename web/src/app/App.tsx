import { RoutedApp } from './RoutedApp';
import type { Route } from './route';

export const appRoutes = Object.values(import.meta.glob<Route>('../screens/*/route.tsx', { eager: true, import: 'default' }));

export function App() {
  return <RoutedApp routes={appRoutes} />;
}
