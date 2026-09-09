import { mountShell } from './shell.js';

// Host/API composition owns authentication and projections. This entry point
// deliberately has no sample data, command dispatch, or stored session bearer.
mountShell(document.querySelector('#app'));
