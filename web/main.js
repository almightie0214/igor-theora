import { mountShell } from './shell.js';

import { mountTasks } from './tasks.js';

const shell = mountShell(document.querySelector('#app'));
const tasks = mountTasks(shell);

// Only an explicit host-side local bypass can bootstrap a browser without a
// credential. This read never grants authority or starts a Run.
try {
  const response = await fetch('/api/local-session', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}', credentials: 'omit', cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(5000) });
  if (response.ok) {
    const session = await response.json();
    if (session.Authentication === 'local-bypass' && typeof session.Project === 'string' && session.Project) {
      await tasks.connectLocal(session.Project);
      shell.useLocalConnection();
    }
  }
} catch { /* Authenticated hosts keep the existing explicit connection form. */ }
