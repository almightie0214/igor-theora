import type { Route } from '../../app/route';
import { GraphScreen } from './GraphScreen';

export default {
  name: 'graph', paths: ['/', '/tasks'],
  when: address => address.list === 'tasks' && address.boardView === 'graph',
  Screen: GraphScreen,
} satisfies Route;
