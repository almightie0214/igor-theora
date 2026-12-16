import { writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const dist = new URL('../internal/theora/console/dist/', import.meta.url)
const target = 'http://127.0.0.1:7317'

export default defineConfig({
  plugins: [react(), {
    name: 'keep-embed-directory',
    apply: 'build',
    closeBundle() { writeFileSync(new URL('.keep', dist), '') },
  }],
  cacheDir: '.vite',
  build: { outDir: fileURLToPath(dist), emptyOutDir: true },
  server: {
    host: '127.0.0.1',
    proxy: {
      '/api/': {
        target, changeOrigin: true, ws: true,
        configure(proxy) {
          // The console checks a terminal WebSocket's Origin as it does a write's.
          proxy.on('proxyReqWs', (outgoing, incoming) => {
            if (incoming.headers.origin === 'http://' + incoming.headers.host) outgoing.setHeader('Origin', target)
          })
          proxy.on('proxyReq', (outgoing, incoming) => {
            if (['POST','PUT','DELETE'].includes(incoming.method || '') && incoming.headers.origin === 'http://' + incoming.headers.host) {
              outgoing.setHeader('Origin', target)
            }
          })
          proxy.on('proxyRes', (upstream, _request, downstream) => {
            if (upstream.headers['content-type'] === 'text/event-stream') {
              downstream.writeHead(200, { ...upstream.headers, 'x-accel-buffering': 'no' })
              downstream.flushHeaders()
            }
          })
        },
      },
    },
  },
})
