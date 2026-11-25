import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'inbox', paths: ['/inbox'],
  ...lazyScreen(() => import('./InboxScreen').then(m => m.InboxScreen)),
} satisfies Route;
