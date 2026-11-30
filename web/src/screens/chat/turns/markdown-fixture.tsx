import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import '../../../styles/tokens.css';
import '../../../styles/astryx-tokens.css';
import '../../../styles/base.css';
import { useState } from 'react';
import astryxSlideStyles from '../../../shell/astryx-slide-rules.css?url&no-inline';
import { createRoot } from 'react-dom/client';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { MarkdownLinksContext, ToastProvider } from '../../../parts/surfaces';
import { AnswerBubble } from './AnswerBubble';
import type { TranscriptTurn } from './types';

type FixtureTheme = 'light' | 'dark';

const sampleAnswer = [
  '전체 검사를 줄이기 위해 아래 구성을 확인하세요: theora://goal/G-1 참고 ![내부 도표](/fixture-blocked-image.png)',
  '',
  '![외부 도표](https://example.invalid/fixture-external.png)',
  '',
  '| 경우 | 지금 | 바꾼 뒤 |',
  '| --- | --- | --- |',
  '| 파일 1개 수정 | 6분 40초 | 약 25초 |',
  '| 공용 꾸러미 수정 | 6분 40초 | 6분 40초 |',
  '',
  '```ts',
  'export function selectPackages(changed: string[]) {',
  '  return changed.length;',
  '}',
  '```',
  '',
  '```svg',
  '<svg xmlns="http://www.w3.org/2000/svg" width="120" height="40" viewBox="0 0 120 40"><rect x="2" y="2" width="116" height="36" rx="6" fill="none" stroke="currentColor"/><text x="60" y="24" text-anchor="middle" fill="currentColor" font-size="12">SVG Diagram</text></svg>',
  '```',
].join('\n');

const sampleTurn: TranscriptTurn = {
  id: 1,
  text: '질문',
  created_at: '2026-11-30T10:00:00Z',
  answer: sampleAnswer,
  answered_at: '2026-11-30T10:01:00Z',
  delivery: 'done',
};

function readInitialTheme(): FixtureTheme {
  return new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light';
}

function Fixture({ mode }: { mode: FixtureTheme }) {
  const [opened, setOpened] = useState('');
  return (
    <Theme theme={neutralTheme} mode={mode}>
      <ToastProvider>
        <MarkdownLinksContext value={{
          projects: [{ id: 'A', name: '본체', current: true }],
          onGoal: (goal, source) => setOpened(`${source}/${goal}`),
        }}>
          {/* 앱 셸처럼 Astryx 띄움 규칙을 미리 불러, 툴팁이 실행 중 <style>을 넣지 않게 한다. */}
          <link id="astryx-layer-slide-rules" rel="stylesheet" href={astryxSlideStyles} />
          <main data-testid="markdown-fixture" style={{ padding: '24px', maxWidth: '640px' }}>
            <AnswerBubble turn={sampleTurn} project="A" scopeKey="A:1" projects={[]} />
            <output data-testid="opened-goal">{opened}</output>
          </main>
        </MarkdownLinksContext>
      </ToastProvider>
    </Theme>
  );
}

/** Static chat markdown fixture mounted inside the built neutral Theme with exact app CSS order. */
export async function mountMarkdownFixture() {
  const mode = readInitialTheme();
  document.documentElement.dataset.palette = mode;
  document.documentElement.dataset.scheme = mode;
  document.documentElement.dataset.theme = mode;
  createRoot(document.getElementById('root')!).render(<Fixture mode={mode} />);
}
