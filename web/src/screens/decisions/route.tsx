import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

const route: Route = {
  name: 'decisions',
  paths: ['/decisions'],
  ...lazyScreen(() => import('./DecisionsScreen').then(m => m.DecisionsScreen)),
};

export default route;
