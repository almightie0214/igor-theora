import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'board', paths: ['/tasks', '/', /^\/task\/[^/]+\/[^/]+$/],
  when: address => address.list === 'tasks' && address.boardView !== 'graph',
  ...lazyScreen(() => import('./BoardScreen').then(m => m.BoardScreen)),
} satisfies Route;
