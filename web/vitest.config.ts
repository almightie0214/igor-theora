import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [react()],
  cacheDir: './test-results/vitest',
  test: {
    cache: false,
    maxWorkers: 2,
    testTimeout: 0,
    hookTimeout: 0,
    forceRerunTriggers: ['**/package.json', '**/{vitest,vite}.config.*', '**/package-lock.json'],
    css: { include: [/\.css\?raw$/] },
    include: ['src/**/*.test.{ts,tsx}'],
    reporters: [
      'default',
      ['junit', { outputFile: 'test-results/junit/vitest.xml', addFileAttribute: true }],
    ],
    environment: 'happy-dom',
    setupFiles: ['./src/test-setup.ts'],
  },
});
