import '@astryxdesign/core/astryx.css';
import '@astryxdesign/theme-neutral/theme.css';
import './styles/tokens.css';
import './styles/astryx-tokens.css';
import './styles/base.css';
import { App } from './app/App';
import { bootConsole } from './app/boot';

const container = document.getElementById('root');
if (!container) throw new Error('Missing console root');
bootConsole({ container, app: <App /> });
