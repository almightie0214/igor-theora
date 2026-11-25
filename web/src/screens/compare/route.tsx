import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'compare', paths: ['/compare', /^\/compare\/report\/[a-z0-9-]{1,24}$/],
  ...lazyScreen(() => import('./CompareScreen').then(m => m.CompareScreen)),
} satisfies Route;
