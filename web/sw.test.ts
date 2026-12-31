// @vitest-environment node
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { expect, it } from 'vitest'

it('behavior 89: a notification navigates the open console or opens its destination in a new window', async () => {
  const origin = 'https://console.example'
  const opened: string[] = []
  let listening = true
  const windows: {url: string; focus(): Promise<unknown>; navigate(url: string): Promise<unknown>}[] = []
  const openWindow = (url: string) => {
    const client = {url, async focus() {return this}, async navigate(next: string) {this.url = next; return this},
      postMessage(data:{notice:string}, [port]:MessagePort[]) {
        if (listening) opened.push(data.notice)
        port.postMessage(listening)
      }}
    windows.push(client)
    return client
  }
  const worker = new EventTarget()
  const self = Object.assign(worker, {location: {origin}, clients: {matchAll: async () => windows, openWindow}})
  runInNewContext(readFileSync(new URL('./public/sw.js', import.meta.url), 'utf8'), {self, URL, MessageChannel, setTimeout, clearTimeout})
  async function click(data: string) {
    let handled: Promise<void> | undefined
    worker.dispatchEvent(Object.assign(new Event('notificationclick'), {notification: {data, close() {}},
      waitUntil(work: Promise<void>) {handled = work}}))
    await handled
  }
  // The client can still report the address it loaded before settings opened over it.
  const existing = openWindow(origin + '/c/spring')
  await click('/c/spring')
  await click('/c/winter')
  expect(opened).toEqual(['/c/spring','/c/winter'])
  expect(existing.url).toBe(origin + '/c/spring')
  listening = false
  await click('/c/winter')
  expect(existing.url).toBe(origin + '/c/winter')
  windows.length = 0
  await click('/task/T-12')
  expect(windows.map(w => w.url)).toEqual([origin + '/task/T-12'])
})
