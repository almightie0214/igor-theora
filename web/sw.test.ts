// @vitest-environment node
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { expect, it, vi } from 'vitest'

it('opens the waiting conversation in the existing console after a permission signal', async () => {
  const origin = 'https://console.ts.net'
  const window = {url: origin+'/settings/permissions', navigate: vi.fn(async () => window), focus: async () => window}
  const clients = {matchAll: async () => [window], openWindow: vi.fn()}
  const showNotification = vi.fn()
  const listeners = new Map<string, (event: object) => void>()
  const self = {
    addEventListener: (kind: string, listener: (event: object) => void) => listeners.set(kind, listener),
    registration: {showNotification}, location: {origin}, clients,
  }
  const list = [{id:'C-8', title:'배포 확인', status:'permission', permission_id:'first', permission_summary:'shell git push'}]
  const fetch = vi.fn(async (path: string) => ({ok:true, json:async () => path === '/api/conversations' ? list : []}))
  runInNewContext(readFileSync(new URL('./public/sw.js', import.meta.url),'utf8'), {self, fetch, URL, URLSearchParams})
  async function emit(kind: string, properties = {}) {
    let work: Promise<void> | undefined
    listeners.get(kind)!({...properties, waitUntil: (promise: Promise<void>) => { work = promise }})
    await work
  }
  await emit('push')
  expect(showNotification).toHaveBeenCalledTimes(1)
  const [title, notice] = showNotification.mock.calls[0]
  expect(title).toContain('허락')
  for (const text of ['배포 확인', 'shell git push']) expect(notice.body).toContain(text)
  for (const id of ['C-8', 'first']) expect(notice.tag).toContain(id)
  await emit('notificationclick', {notification:{data:notice.data, close:vi.fn()}})
  expect(window.navigate).toHaveBeenCalledExactlyOnceWith(origin+'/c/C-8')
  expect(clients.openWindow).not.toHaveBeenCalled()
})
