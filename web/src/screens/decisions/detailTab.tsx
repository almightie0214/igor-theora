import type { DetailTabRegistration } from '../detail/tabs';
import { DecisionTab } from './DecisionTab';

const registration: DetailTabRegistration = {
  id: 'decision',
  Component: DecisionTab,
};

export default registration;
