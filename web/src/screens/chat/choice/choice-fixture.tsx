import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../../../styles/tokens.css';
import '../../../styles/astryx-tokens.css';
import '../../../styles/base.css';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { createRoot } from 'react-dom/client';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { PendingChoiceCard } from './PendingChoiceCard';

export function mountChoiceFixture() {
  document.documentElement.dataset.palette = 'light';
  document.documentElement.dataset.scheme = 'light';
  const decision = { questions: [
    { title: '어느 방법으로 할까요?', description: '구현 방법을 골라 주세요.', recommended: 'a', options: [
      { id: 'a', label: '첫 방식', description: '권장하는 방법' },
      { id: 'b', label: '둘째 방식', description: '대안으로 쓸 방법' },
      { id: 'c', label: '셋째 방식', description: '다른 방법' },
    ] },
    { title: '언제 할까요?', options: [{ id: 'now', label: '지금' }] },
  ] };
  createRoot(document.getElementById('root')!).render(<Theme theme={neutralTheme} mode="light">
    <ConsoleDataProvider store={new ConsoleStore(new ApiClient())}>
      <main style={{ maxWidth: 460 }}><PendingChoiceCard chatId={1} project="A" turn={{ id: 2 }} decision={decision} /></main>
    </ConsoleDataProvider>
  </Theme>);
}
