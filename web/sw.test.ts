// @vitest-environment node
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { expect, it } from 'vitest'

it('behavior 89: a notification navigates the open console or opens its destination in a new window', async () => {
  const origin = 'https://console.example'
  const windows: {url: string; focus(): Promise<unknown>; navigate(url: string): Promise<unknown>}[] = []
  const openWindow = (url: string) => {
    const client = {url, async focus() {return this}, async navigate(next: string) {this.url = next; return this}}
    windows.push(client)
    return client
  }
  const worker = new EventTarget()
  const self = Object.assign(worker, {location: {origin}, clients: {matchAll: async () => windows, openWindow}})
  runInNewContext(readFileSync(new URL('./public/sw.js', import.meta.url), 'utf8'), {self, URL})
  async function click(data: string) {
    let handled: Promise<void> | undefined
    worker.dispatchEvent(Object.assign(new Event('notificationclick'), {notification: {data, close() {}},
      waitUntil(work: Promise<void>) {handled = work}}))
    await handled
  }
  const existing = openWindow(origin + '/')
  await click('/c/spring')
  expect(existing.url).toBe(origin + '/c/spring')
  windows.length = 0
  await click('/task/T-12')
  expect(windows.map(w => w.url)).toEqual([origin + '/task/T-12'])
})

it('shows each notice of the console once, and only the name when it cannot ask', async () => {
  let shown: unknown[] = []
  const self = Object.assign(new EventTarget(), {clients: {matchAll: async () => []}, registration: {showNotification(title: string, options: {body?: string; tag?: string; data?: string}) {
    shown.push([title, options.body, options.tag, options.data])
  }}})
  const kept = new Map<string, Response>()
  const caches = {open: async () => ({match: async (key: string) => kept.get(key)?.clone(), put: async (key: string, value: Response) => void kept.set(key, value)})}
  const asked = {id: 'C-0', path: '/c/C-0', title: '답을 기다림 · 인쇄', body: '표지', at: '2026-12-20T08:00:00.123456789Z'}
  const stopped = {id: 'T-7', path: '/task/T-7', title: '색인', body: '멈춤', at: '2026-12-20T08:05:00Z'}
  let answer = () => Response.json([asked])
  runInNewContext(readFileSync(new URL('./public/sw.js', import.meta.url), 'utf8'), {self, caches, Response, fetch: async () => answer()})
  async function push() {
    shown = []
    let work: Promise<void> | undefined
    self.dispatchEvent(Object.assign(new Event('push'), {waitUntil(p: Promise<void>) {work = p}}))
    await work
    return shown
  }
  expect(await push()).toEqual([['답을 기다림 · 인쇄', '표지', 'C-0', '/c/C-0']])
  answer = () => Response.json([asked, stopped])
  expect(await push()).toEqual([['색인', '멈춤', 'T-7', '/task/T-7']])
  answer = () => { throw new TypeError('offline') }
  expect(await push()).toEqual([['Theora', undefined, 'theora', undefined]])
})
