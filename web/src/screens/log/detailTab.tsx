import type { DetailTabRegistration } from '../detail/tabs';
import { TaskLogTab } from './LogTab';

const registration: DetailTabRegistration = { id: 'log', Component: TaskLogTab };
export default registration;
