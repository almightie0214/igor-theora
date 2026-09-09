import { mountShell } from './shell.js';

import { mountTasks } from './tasks.js';

// Authentication is explicit and memory-only; mounting never dispatches a command.
mountTasks(mountShell(document.querySelector('#app')));
