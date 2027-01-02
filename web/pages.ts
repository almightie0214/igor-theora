import { useEffect, useEffectEvent, useRef } from 'react'
import { conversationEndpoint, panelPath, request } from './api'
import { hideSecrets } from './Secret'
import { say } from './text'
import { toastMeanwhile } from './Toast'
import { useRead } from './useRead'

/** What the model did with the browser, or with the windows of a program. */
export type Deed = 'apps' | 'open' | 'look' | 'click' | 'type' | 'key' | 'scroll' | 'size' | 'errors' | 'handover'
export const deed: Record<Deed, (target: string) => string> = {
  apps: () => say('열린 앱 봄'), open: at => say('{at} 열기', {at}), click: name => say('‘{name}’ 누름', {name}), type: name => say('‘{name}’에 씀', {name}), key: key => say('{key} 누름', {key}),
  look: () => say('화면 봄'), scroll: () => say('굴림'), size: () => say('화면 크기 바꿈'), errors: () => say('오류 봄'), handover: () => say('사람에게 넘김'),
}

/** A page of the browser that a conversation has open. */
export interface PageState {
  id: string; /** It is of this computer. */ local: boolean; address: string; title: string
  loading?: boolean; back?: boolean; forward?: boolean; /** The page that opened it, or `model`. */ from?: string
  /** How many errors a page of this computer has. */ faults?: number
  /** The width that somebody gave it, none for that of the screen. */ width?: number
  /** Who has it: the model from what it does there until its turn ends, the person after they took it over, or nobody. */
  by?: 'model' | 'person'; did?: {action: Deed; target?: string}; /** The model waits for the person to do something here. */ wants?: boolean
  asks?: {kind: string; text: string; answer?: string}
  /** Why the address could not be shown, and the places that would have to be allowed for it. */ failed?: string; places?: string[]
  note?: {text: string; address?: string; places?: string[]}
}
/** GET /api/conversations/{id}/pages. run tells the browser from the one before it, and none is that this computer has no browser. */
export interface Pages { run: string; pages: PageState[]; none: boolean }

const endpoint = (conversation: string, id = '') => conversationEndpoint(conversation) + '/pages' + (id && '/' + id)
export const readPages = (conversation: string) => request<Pages>(endpoint(conversation))
/** Opens an address in a new page. With `again` one that shows it already will do. The browser may have to start for that, for minutes
 * where it comes from a slow disk, so whoever waits hears of it. */
export async function openPage(conversation: string, address: string, again = false) {
  let told = () => {}
  const late = setTimeout(() => { told = toastMeanwhile(say('브라우저를 켜는 중입니다. 처음에는 오래 걸릴 수 있습니다')) }, 3000)
  try { return await request<PageState>(endpoint(conversation), {address, again}) } finally { clearTimeout(late); told() }
}
export const closePage = (conversation: string, id: string) => request(endpoint(conversation, id), undefined, undefined, 'DELETE')
/** Does something with a page. An address of the other kind opens another one, which then is the answer. */
export const turnPage = (conversation: string, id: string, what: string, how: object = {}) => request<PageState>(endpoint(conversation, id), {do: what, ...how})
/** What went wrong at a page. */
export interface Fault { what: string; where?: string; times: number }
export const pageErrors = (conversation: string, id: string) => endpoint(conversation, id) + '/errors'
/** What a person picked in a page. That of another computer comes without HTML. */
export interface Picked { text: string; html?: string; local?: boolean }
export const pageScreen = (conversation: string, id: string) => endpoint(conversation, id) + '/ws'

/** Whether an address is of this computer by its name. */
export const isLocal = (address: string) => /^(localhost|.+\.localhost|127(\.\d+){3}|\[::1\])$/.test(new URL(address).hostname)
/** Reads what a person wrote for an address. They leave out how it starts. */
export function readTyped(words: string) {
  const text = words.trim(), whole = text.includes('://'), at = !/\s/.test(text) && URL.parse(whole ? text : 'https://' + text)
  if (whole && !/^https?:/i.test(text)) throw new Error(say('http나 https로 시작하는 주소만 열 수 있습니다'))
  if (!at || at.username || at.password || !whole && !at.hostname.includes('.') && !isLocal(at.href)) throw new Error(say('주소가 아닙니다'))
  if (!whole && isLocal(at.href)) at.protocol = 'http:'
  return at.href
}
/** What of an address can be told: what follows the path on the web can be a login. */
export function plainOf(address: string) {
  const at = URL.parse(address)
  return !at ? '' : isLocal(at.href) ? at.href : at.origin + at.pathname
}
/** An address in few words. */
export function shortOf(address: string) {
  if (!URL.canParse(address)) return ''
  const {host, pathname} = new URL(address)
  return hideSecrets(host + (pathname === '/' ? '' : pathname))
}
/** What the panel keeps of a page: where it was, to open it again. */
export const pagePath = (conversation: string, {id, address}: Pick<PageState, 'id' | 'address'>) => panelPath(conversation, 'web', {page: id, url: plainOf(address)})

/** Reads the pages of a conversation while the panel shows or lists them, and after one opened or closed. `lost` takes out those that were
 * closed, and `came` puts in one that a page opened. Those that ended with the browser stay, and can be opened again. */
export function usePages(conversation: string, wanted: boolean, version: number, lost: (closed: string[]) => void, came: (page: PageState) => void): Pages | undefined {
  const data = useRead<Pages>(conversation && (wanted || version) ? endpoint(conversation) : '', version)?.data, last = useRef<Pages>(undefined)
  const take = useEffectEvent((now: Pages) => {
    const was = last.current
    last.current = now
    if (was?.run !== now.run) return
    const gone = was.pages.filter(({id}) => !now.pages.some(p => p.id === id)).map(({id}) => id)
    if (gone.length) lost(gone)
    for (const page of now.pages) if (page.from && !was.pages.some(({id}) => id === page.id)) came(page)
  })
  useEffect(() => { if (data) take(data) }, [data])
  return data
}
