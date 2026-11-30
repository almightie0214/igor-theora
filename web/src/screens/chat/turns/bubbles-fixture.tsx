import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../../../styles/tokens.css';
import '../../../styles/astryx-tokens.css';
import '../../../styles/base.css';
import { createRoot } from 'react-dom/client';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { ToastProvider } from '../../../parts/surfaces';
import { LiveResponse } from '../LiveResponse';
import { DesignStream } from '../stream';
import { ChatReading } from '../ChatReading';
import { timeline } from '../timeline';
import { ChatTranscript } from './ChatTranscript';
import '../chat.css';

const at = '2026-11-30T10:00:00Z';
const turn = { id: 1, text: '내 글', created_at: at, answer: '설계자 답', answered_at: at, delivery: 'done' };
const local = { key: 'local', at, payload: { text: '로컬 글', request_id: 'local' }, files: [], state: 'sending' } as const;
const identity = { chat: 1, turn: 2, run: 3, project: 'A' };
const stream = new DesignStream(identity, () => { throw Error('Unexpected stream connection'); }, () => {});
const state = { seq: 1, status: '', done: false, items: [{ request: 1, attempt: 1, item: 1, kind: 'reply', text: '답 후보' }] };

export function mountBubbles() {
  document.documentElement.dataset.palette = 'light';
  document.documentElement.dataset.scheme = 'light';
  const store = new ConsoleStore(new ApiClient());
  createRoot(document.getElementById('root')!).render(<Theme theme={neutralTheme} mode="light"><ConsoleDataProvider store={store}>
    <ToastProvider><main style={{ width: 'min(460px, 100%)' }}><ChatReading owner="A:1" active>
      <ChatTranscript project="A" turns={[turn]} items={timeline([turn], [])} active={false}
        profile={{ name: '코리스', avatar: 'sample photo' }} localRequests={[local]} />
      <LiveResponse identity={identity} state={state} stream={stream} active />
    </ChatReading></main></ToastProvider>
  </ConsoleDataProvider></Theme>);
}
