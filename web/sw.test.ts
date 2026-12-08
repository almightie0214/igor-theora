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
