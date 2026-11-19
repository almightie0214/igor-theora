import { RoutedApp } from './RoutedApp';
import type { Route } from './route';

const routes = Object.values(import.meta.glob<Route>('../screens/*/route.tsx', { eager: true, import: 'default' }));

export function App() {
  return <RoutedApp routes={routes} />;
}
