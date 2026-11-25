import { mkdirSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';
import type { Plugin } from 'vite';
import { fixturePort, fixtureProxy, loopback } from './fixture-proxy.ts';

const port = Number(process.env.THEORA_FIXTURE_PORT ?? fixturePort);
if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Invalid fixture port');

const outDir = resolve(import.meta.dirname, '../cmd/theora/console/dist');

function keepEmbeddedDir(): Plugin {
  return {
    name: 'theora-keep-dist',
    closeBundle() {
      mkdirSync(outDir, { recursive: true });
      writeFileSync(resolve(outDir, '.keep'), '');
    },
  };
}

export default defineConfig({
  plugins: [react(), fixtureProxy(port), keepEmbeddedDir()],
  cacheDir: './test-results/vite',
  build: { outDir, emptyOutDir: true, cssCodeSplit: false },
  server: { host: loopback, strictPort: true, cors: false },
});
