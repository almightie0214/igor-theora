import { accessSync, constants, statSync } from 'node:fs';
import { delimiter, resolve } from 'node:path';

function executable(path: string): boolean {
  try {
    accessSync(path, constants.X_OK);
    return statSync(path).isFile();
  } catch { return false; }
}

export function chromiumExecutable(): string {
  const windows = process.platform === 'win32';
  const names = ['msedge', 'chrome', 'chromium', 'chromium-browser'].map(name => windows ? `${name}.exe` : name);
  const installed = [
    'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
    'C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe',
    'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
    'C:\\Program Files (x86)\\Google\\Chrome\\Application\\chrome.exe',
  ];
  const paths = (process.env.PATH ?? '').split(delimiter).filter(Boolean);
  const candidates = [...(windows ? installed : []), ...names.flatMap(name => paths.map(dir => resolve(dir, name)))];
  const path = candidates.find(executable);
  if (!path) throw new Error('Install Edge, Chrome or Chromium before running the console browser tests.');
  return path;
}
