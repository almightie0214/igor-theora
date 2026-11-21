import type { Route } from '../../app/route';
import { DecisionsScreen } from './DecisionsScreen';

const route: Route = {
  name: 'decisions',
  paths: ['/decisions'],
  Screen: DecisionsScreen,
};

export default route;
