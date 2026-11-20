import type { Route } from '../../app/route';
import { BoardScreen } from './BoardScreen';

export default {
  name: 'board', paths: ['/tasks', '/', /^\/task\/[^/]+\/[^/]+$/],
  when: address => address.list === 'tasks' && (address.boardView !== 'graph' || Boolean(address.taskId)), Screen: BoardScreen,
} satisfies Route;
