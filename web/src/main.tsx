import { createRoot } from 'react-dom/client';
import { App } from './app/App';
import { ScreenError } from './app/ErrorBoundary';
import { loadLanguage } from './app/language';
import { startTheme } from './app/theme';
import './styles/tokens.css';
import './styles/base.css';

const container = document.getElementById('root');
if (!container) throw new Error('Missing console root');
const root = createRoot(container);

startTheme();
loadLanguage().then(
  () => root.render(<App />),
  error => {
    console.error(error);
    root.render(<ScreenError />);
  },
);
