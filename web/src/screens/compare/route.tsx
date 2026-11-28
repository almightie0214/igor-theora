import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'compare', paths: ['/compare', /^\/compare\/report\/G-[1-9]\d*$/],
  ...lazyScreen(() => import('./CompareScreen').then(m => m.CompareScreen)),
} satisfies Route;
