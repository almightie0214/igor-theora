import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
assert.ok(process.env.BROWSER_PATH, 'Set BROWSER_PATH to native Chromium/Edge');
assert.ok(process.env.TASK_TMP, 'Set TASK_TMP to relay paths.tmp');
const result = spawnSync('go', ['test', './internal/bridge', '-run', '^TestUIBackendAcceptance$', '-count=1', '-v'], {
  cwd: new URL('..', import.meta.url), stdio: 'inherit',
  env: { ...process.env, THEORA_UI_ACCEPTANCE: '1', TMP: process.env.TASK_TMP, TMPDIR: process.env.TASK_TMP, TEMP: process.env.TASK_TMP },
});
if (result.error) throw result.error;
process.exitCode = result.status ?? 1;
