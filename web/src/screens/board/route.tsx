import type { Route } from '../../app/route';
import { BoardScreen } from './BoardScreen';

export default {
  name: 'board', paths: ['/tasks', '/'],
  when: address => address.list === 'tasks' && address.boardView !== 'graph', Screen: BoardScreen,
} satisfies Route;
