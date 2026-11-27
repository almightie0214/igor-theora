import { useLayoutEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { ChatReading } from './ChatReading';
import './chat.css';
import '../../styles/tokens.css';

function Fixture() {
  const [count, setCount] = useState(80), [hidden, setHidden] = useState(false), [owner, setOwner] = useState('A');
  useLayoutEffect(() => {
    Object.assign(window, { fixture: { append() { setCount(n => n + 1); }, hide: setHidden, owner: setOwner } });
  }, []);
  return <main className="chat-pane">
    <div hidden={hidden} inert={hidden} className="fixture-pane">
      <ChatReading owner={owner} active={!hidden}>
        {Array.from({ length: count }, (_, i) => <p key={i} data-reading-key={String(i)}>{owner} item {i} · {'readable text '.repeat(20)}</p>)}
      </ChatReading>
    </div><textarea aria-label="Compose" defaultValue="unsent draft" />
  </main>;
}

/** Real chat reading surface; the browser test drives it through window.fixture. */
export async function mountChatReadingFixture() {
  createRoot(document.getElementById('root')!).render(<Fixture />);
}
