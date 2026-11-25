import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'projects', paths: ['/projects'],
  ...lazyScreen(() => import('./ProjectsScreen').then(m => m.ProjectsScreen)),
} satisfies Route;
