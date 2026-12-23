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
  async function click(data: {conversation?: string; task?: string}) {
    let handled: Promise<void> | undefined
    worker.dispatchEvent(Object.assign(new Event('notificationclick'), {notification: {data, close() {}},
      waitUntil(work: Promise<void>) {handled = work}}))
    await handled
  }
  const existing = openWindow(origin + '/')
  await click({conversation: 'spring'})
  expect(existing.url).toBe(origin + '/c/spring')
  windows.length = 0
  await click({task: 'T-12'})
  expect(windows.map(w => w.url)).toEqual([origin + '/task/T-12'])
})

it('shows the notices the console wrote, and only the name when it cannot ask', async () => {
  const shown: unknown[] = []
  const self = Object.assign(new EventTarget(), {registration: {showNotification(title: string, options: {body?: string; tag?: string; data: unknown}) {
    shown.push([title, options.body, options.tag, options.data])
  }}})
  let answer = () => Response.json([
    {title: '답 기다림', body: '인쇄 · 표지', tag: 'C-0/a0', conversation: 'C-0'},
    {title: 'T-7 멈춤', tag: 'T-7', conversation: 'C-1', task: 'T-7'},
  ])
  runInNewContext(readFileSync(new URL('./public/sw.js', import.meta.url), 'utf8'), {self, fetch: async () => answer()})
  async function push() {
    let work: Promise<void> | undefined
    self.dispatchEvent(Object.assign(new Event('push'), {waitUntil(p: Promise<void>) {work = p}}))
    await work
  }
  await push()
  expect(shown).toEqual([
    ['답 기다림', '인쇄 · 표지', 'C-0/a0', {conversation: 'C-0', task: undefined}],
    ['T-7 멈춤', undefined, 'T-7', {conversation: 'C-1', task: 'T-7'}],
  ])
  shown.length = 0
  answer = () => { throw new TypeError('offline') }
  await push()
  expect(shown).toEqual([['Theora', undefined, undefined, {}]])
})
