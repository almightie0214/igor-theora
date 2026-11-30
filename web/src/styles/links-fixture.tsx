import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import './tokens.css';
import './astryx-tokens.css';
import './base.css';
import '../parts/surfaces/surfaces.css';
import { createRoot } from 'react-dom/client';
import { Button } from '@astryxdesign/core/Button';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';

type FixtureTheme = 'light' | 'dark';

function readInitialTheme(): FixtureTheme {
  return new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light';
}

function Fixture({ mode }: { mode: FixtureTheme }) {
  return (
    <Theme theme={neutralTheme} mode={mode}>
      <main className="fixture-links">
        <a data-testid="bare-link" href="#bare">꾸밈 없는 링크</a>
        <div className="surface-markdown">
          <p><a data-testid="markdown-link" href="#markdown">마크다운 링크</a></p>
        </div>
        <a data-testid="classed-link" className="fixture-custom-link" href="#classed">클래스 지정 링크</a>
        <Button data-testid="astryx-link-button" href="#astryx" variant="ghost" size="sm" label="Astryx 링크 버튼" />
      </main>
    </Theme>
  );
}

/** Static links fixture mounted inside the built neutral Theme with exact app CSS order. */
export async function mountLinksFixture() {
  const mode = readInitialTheme();
  document.documentElement.dataset.palette = mode;
  document.documentElement.dataset.scheme = mode;
  document.documentElement.dataset.theme = mode;
  createRoot(document.getElementById('root')!).render(<Fixture mode={mode} />);
}
