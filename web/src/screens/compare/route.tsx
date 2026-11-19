import type { Route } from '../../app/route';
import { CompareScreen } from './CompareScreen';
export default { name: 'compare', paths: ['/compare', /^\/compare\/report\/[a-z0-9-]{1,24}$/], Screen: CompareScreen } satisfies Route;
