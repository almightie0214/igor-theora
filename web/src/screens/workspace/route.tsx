import type { Route } from '../../app/route';
import { WorkspaceScreen } from './WorkspaceScreen';

export default { name: 'workspace', paths: ['/', '/design', /^\/goal\/[^/]+$/, /^\/design\/\d+$/, /^\/task\/[^/]+\/[^/]+$/],
  when: address => address.path !== '/' || !address.query.has('view'), Screen: WorkspaceScreen } satisfies Route;
