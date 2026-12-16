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

it('shows the waiting question or permission with the conversation title and ask summary', async () => {
  const notices: {title:string; body:string; tag:string}[] = []
  const self = Object.assign(new EventTarget(), {registration:{showNotification(title:string, data:{body:string; tag:string}) {
    notices.push({title,body:data.body,tag:data.tag})
  }}})
  const rows = ['question','permission'].map((ask_kind,i) => ({id:'C-'+i,title:'인쇄',status:'asking',ask_id:'a'+i,ask_kind,ask_summary:['표지 · 인쇄','셸 sort'][i]}))
  const fetch = async (path:string) => Response.json(path === '/api/conversations' ? rows : [])
  runInNewContext(readFileSync(new URL('./public/sw.js',import.meta.url),'utf8'),{self,fetch,URLSearchParams})
  let work: Promise<void> | undefined
  self.dispatchEvent(Object.assign(new Event('push'),{waitUntil(p:Promise<void>){work=p}}))
  await work
  expect(notices.map(n => [n.title,n.body,n.tag])).toEqual([
    ['답 기다림','인쇄 · 표지 · 인쇄','C-0/a0'], ['허락 기다림','인쇄 · 셸 sort','C-1/a1'],
  ])
})

it('Task 멈춤 알림에는 상태만 표시한다', async () => {
  const notices: string[] = []
  const self = Object.assign(new EventTarget(), {registration:{showNotification(title:string, data:{body:string}) {
    notices.push(title + data.body)
  }}})
  const fetch = async (path:string) => Response.json(path === '/api/conversations' ? [] :
    [{task:'T-7',kind:'stop',choice:'canceled'}])
  runInNewContext(readFileSync(new URL('./public/sw.js',import.meta.url),'utf8'),{self,fetch,URLSearchParams})
  let work: Promise<void> | undefined
  self.dispatchEvent(Object.assign(new Event('push'),{waitUntil(p:Promise<void>){work=p}}))
  await work
  expect(notices).toEqual(['T-7 멈춤'])
})
