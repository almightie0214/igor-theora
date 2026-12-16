import { closeSync, openSync, readSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const dist = new URL('../internal/theora/console/dist/', import.meta.url)
const home = process.env.THEORA_HOME ?? fileURLToPath(new URL('../.theora/', import.meta.url))

function consoleTarget() {
  const path = join(home, 'data', 'console.lock')
  const fd = openSync(path, 'r')
  try {
    // Byte zero is exclusively locked on Windows. Read only the published port.
    const data = Buffer.alloc(7)
    const size = readSync(fd, data, 0, data.length, 1)
    const port = data.toString('latin1', 0, size)
    if (!/^[1-9]\d{0,4}\n?$/.test(port) || Number(port) > 65535) {
      throw new Error(path + ' · 콘솔 포트 번호가 올바르지 않습니다')
    }
    return 'http://127.0.0.1:' + Number(port)
  } finally {
    closeSync(fd)
  }
}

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
        changeOrigin: true, ws: true,
        configure(proxy, options) {
          // Resolve on each request, including WebSocket upgrades after a console restart.
          options.bypass = () => { options.target = consoleTarget() }
          // The console checks a terminal WebSocket's Origin as it does a write's.
          proxy.on('proxyReqWs', (outgoing, incoming) => {
            if (incoming.headers.origin === 'http://' + incoming.headers.host) outgoing.setHeader('Origin', 'http://' + outgoing.getHeader('host'))
          })
          proxy.on('proxyReq', (outgoing, incoming) => {
            if (['POST','PUT','DELETE'].includes(incoming.method || '') && incoming.headers.origin === 'http://' + incoming.headers.host) {
              outgoing.setHeader('Origin', 'http://' + outgoing.getHeader('host'))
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
