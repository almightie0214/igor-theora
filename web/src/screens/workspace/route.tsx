import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'workspace', paths: ['/', '/design', /^\/goal\/[^/]+$/, /^\/design\/\d+$/, /^\/task\/[^/]+\/[^/]+$/],
  when: address => address.path !== '/' || !address.query.has('view'),
  ...lazyScreen(() => import('./WorkspaceScreen').then(m => m.WorkspaceScreen)),
} satisfies Route;
