import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'graph', paths: ['/', '/tasks', /^\/task\/[^/]+\/[^/]+$/],
  when: address => address.list === 'tasks' && address.boardView === 'graph',
  ...lazyScreen(() => import('./GraphScreen').then(m => m.GraphScreen)),
} satisfies Route;
