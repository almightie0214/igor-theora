import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

const route: Route = {
  name: 'done',
  paths: ['/done', /^\/task\/[^/]+\/[^/]+$/],
  when: address => address.list === 'done',
  ...lazyScreen(() => import('./HistoryScreen').then(m => m.HistoryScreen)),
};
export default route;
