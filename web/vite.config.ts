import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';
import { fixturePort, fixtureProxy, loopback } from './fixture-proxy.ts';

const port = Number(process.env.THEORA_FIXTURE_PORT ?? fixturePort);
if (!Number.isInteger(port) || port < 1 || port > 65535) throw new Error('Invalid fixture port');

export default defineConfig({
  plugins: [react(), fixtureProxy(port)],
  cacheDir: './test-results/vite',
  server: { host: loopback, strictPort: true, cors: false },
  preview: {
    host: loopback,
    strictPort: true,
    cors: false,
    headers: { 'Content-Security-Policy': "default-src 'self'" },
  },
});
