import { App } from './app/App';
import { bootConsole } from './app/boot';
import './styles/tokens.css';
import './styles/base.css';

const container = document.getElementById('root');
if (!container) throw new Error('Missing console root');
bootConsole({ container, app: <App /> });
