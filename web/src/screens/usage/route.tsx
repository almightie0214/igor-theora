import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'usage', paths: ['/usage', '/usage-view'],
  ...lazyScreen(() => import('./UsageScreen').then(m => m.UsageScreen)),
} satisfies Route;
