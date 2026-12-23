import { defineConfig } from 'vitest/config'

export default defineConfig({ cacheDir: '.vite', server: { fs: { allow: ['..'] } }, test: { environment: 'happy-dom' } })
