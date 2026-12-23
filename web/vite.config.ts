import { spawnSync } from 'node:child_process'
import { closeSync, openSync, readdirSync, readSync, rmSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const dist = new URL('../internal/theora/console/dist/', import.meta.url)
const home = process.env.THEORA_HOME ?? fileURLToPath(new URL('../.theora/', import.meta.url))

function consoleLocked(fd: number) {
  if (process.platform === 'win32') {
    // LockFileEx prevents other processes from reading byte zero.
    try {
      readSync(fd, Buffer.alloc(1), 0, 1, 0)
      return false
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === 'EBUSY') return true
      throw err
    }
  }
  // Linux flock is advisory. Probe the same open file via inherited descriptor 3.
  const probe = spawnSync('flock', ['--shared', '--nonblock', '--conflict-exit-code', '42', '3'],
    {stdio:['ignore', 'ignore', 'pipe', fd], encoding:'utf8'})
  if (probe.error) throw probe.error
  if (probe.status === 42) return true
  if (probe.status === 0) return false
  throw new Error('콘솔 잠금 확인 실패 · ' + (probe.stderr || probe.signal || probe.status))
}

function consoleTarget() {
  const path = join(home, 'data', 'console.lock')
  const stopped = new Error('이 홈의 콘솔이 실행 중이지 않습니다. 먼저 콘솔을 켜세요 · ' + path)
  let fd: number
  try {
    fd = openSync(path, 'r')
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === 'ENOENT') throw stopped
    throw err
  }
  try {
    if (!consoleLocked(fd)) throw stopped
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

export default defineConfig(({command}) => ({
  plugins: [react(), {
    name: 'keep-embed-directory',
    apply: 'build',
    // Go embed and concurrent snapshots always need the tracked placeholder.
    buildStart() {
      for (const entry of readdirSync(dist)) {
        if (entry !== '.keep') rmSync(join(fileURLToPath(dist), entry), {recursive:true})
      }
    },
  }],
  cacheDir: '.vite',
  resolve: {alias: {'elkjs/lib/elk.bundled.js': fileURLToPath(new URL('elk.ts', import.meta.url))}},
  build: {
    outDir: fileURLToPath(dist), emptyOutDir: false,
    // Diagrams are drawn in a page of their own. See diagram.html.
    rolldownOptions: {input: ['index.html', 'diagram.html'].map(name => fileURLToPath(new URL(name, import.meta.url)))},
  },
  server: {
    host: '127.0.0.1',
    fs: {allow: ['..']},
    proxy: {
      '/api/': {
        target: command === 'serve' ? consoleTarget() : undefined,
        changeOrigin: true, ws: true,
        configure(proxy) {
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
}))
