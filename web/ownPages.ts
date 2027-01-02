import { useEffect, useEffectEvent, useSyncExternalStore } from 'react'
import { actionIds, actions, keysOf, placeOfKey } from './actions'
import { panelPath } from './api'
import { send } from './Desktop'
import { found, readPage, settle } from './page'
import { isLocal } from './pages'
import { readScreen } from './route'
import { change, shownTab, swapItem, type Layout } from './tabs'
import { say } from './text'
import type { usePanel } from './usePanel'

/** The pages that only the person has: the Windows app draws them behind the console, which leaves a hole over them. The app
 * hears of them in messages that begin with `web`, and tells of them with the event theora-web. */

interface State { url: string; title: string; loading: boolean; back: boolean; forward: boolean; /** Why it could not be shown. */ failure: string }
/** Something that a page wanted and did not get. */
export interface Barred { kind: 'console' | 'program' | 'window' | 'permission'; what: string }
export interface Download { n: number; name: string; received: number; /** -1 if nobody knows. */ total: number; done: boolean; failed: boolean }
export interface OwnPage extends State { /** The app has it open, and it is behind the hole. */ live: boolean; drawn: boolean; /** Why it ended. */ gone: string; note?: Barred; downloads: Download[] }

const pages = new Map<string, OwnPage>(), openers = new Map<string, string>(), readers = new Set<() => void>()
/** Those that the person opened here. Another program can call the app with the address of one, which must not open by itself. */
const asked = new Set<string>()
const none: OwnPage = {url: '', title: '', loading: false, back: false, forward: false, failure: '', live: false, drawn: false, gone: '', downloads: []}
let version = 0
export const ownPage = (id: string) => pages.get(id) ?? none
export function changeOwn(id: string, to: Partial<OwnPage>) {
  pages.set(id, {...ownPage(id), ...to})
  version++
  for (const tell of readers) tell()
}
const subscribe = (tell: () => void) => { readers.add(tell); return () => { readers.delete(tell) } }
export const useOwnPage = (id: string) => useSyncExternalStore(subscribe, () => ownPage(id))
export const isAsked = (id: string) => asked.has(id) || found.some(item => own(item) === id)
export function askFor(id: string) { asked.add(id); changeOwn(id, {}) }
/** Draws again whenever one of them changes. */
export const useOwnTitles = () => useSyncExternalStore(subscribe, () => version)

const ask = (what: object) => send('web ' + JSON.stringify(what))
export const turnOwn = (id: string, what: 'go' | 'back' | 'forward' | 'reload' | 'stop' | 'focus' | 'tools' | 'cancel' | 'folder' | 'close', how: {url?: string; file?: number} = {}) => ask({do: what, id, ...how})

/** What waits for an answer of the app: the picture of a page, the site whose data it cleared, or that all of it is gone. */
const waits = new Map<string, {done: (answer: string) => void; failed: (e: Error) => void}>()
const wait = (what: 'snap' | 'clear' | 'wipe', id = '') => new Promise<string>((done, failed) => { waits.set(id, {done, failed}); ask({do: what, id}) }).finally(() => waits.delete(id))
export const snapOwn = (id: string) => wait('snap', id).then(data => fetch('data:image/jpeg;base64,' + data)).then(r => r.blob())
export const clearOwn = (id: string) => wait('clear', id)
export const wipeOwn = () => wait('wipe')

/** The address of such a page in the panel. A login can end with its key behind the #, which is not kept. */
export function ownPath(conversation: string, url: string, id: string = crypto.randomUUID()) {
  const at = new URL(url)
  asked.add(id)
  if (at.hash.includes('=')) at.hash = ''
  return panelPath(conversation, 'web', {own: id, url: at.href})
}
const own = (item: string) => readScreen(item).own
/** Where one is in the panel that shows an address already. */
export const ownAt = (conversation: string, url: string) => shownTab(readPage().layout!).panel?.items.find(item => {
  const at = readScreen(item)
  return at.own && at.conversation === conversation && (ownPage(at.own).url || at.url) === url
})

/** The holes in sight, and whether something of the console lies over each. */
const holes = new Map<HTMLElement, {id: string; url: string; covered: boolean}>()
let kept: string[] | undefined, told = '', number = 0
/** The keys that a page does not get: those that the terminal gives up too, and those that a browser keeps for itself. */
const keys = () => [...actionIds.filter(id => actions[id].terminal && !actions[id].only && !id.startsWith('zoom')).flatMap(id => [keysOf(id).key, keysOf(id).app]), 'Ctrl+L', ...Array.from({length: 9}, (_, i) => 'Ctrl+' + (i + 1))]
  .flatMap(key => key ? [placeOfKey(key)] : [])

/** Whether something of the console is being dragged. It may be dropped where nothing is to be seen before it comes. */
let dragged = false
export function coverPages(on: boolean) {
  if (dragged === on) return
  dragged = on
  tell()
}
// An image or text selection can start a native drag. The source may disappear before dragend.
window.addEventListener('dragstart', () => {
  coverPages(true)
  const controller = new AbortController()
  for (const name of ['dragend', 'pointermove', 'pointerdown']) window.addEventListener(name, () => {
    controller.abort()
    coverPages(false)
  }, {signal: controller.signal, capture: true})
}, true)

/** Tells the app how the console has the pages now, if that changed. */
function tell() {
  if (!kept) return
  const shown = [...holes].map(([hole, {id, url: first}]) => {
    const {left, top, right, bottom} = hole.getBoundingClientRect(), [x, y, to, low] = [left, top, right, bottom].map(n => Math.round(n * devicePixelRatio))
    return {id, url: ownPage(id).url || first, x, y, width: to - x, height: low - y}
  })
  // The place of one that comes back is painted until the app tells that it is there.
  for (const [id, {drawn}] of pages) if (drawn && !shown.some(page => page.id === id)) changeOwn(id, {drawn: false})
  const state = {shown, keep: kept, covered: dragged || [...holes.values()].some(hole => hole.covered), keys: keys()}, now = JSON.stringify(state)
  if (now === told) return
  number = Math.max(number + 1, Date.now())
  ask({state: {...state, n: number, fresh: !told}})
  told = now
}

/** Shows a page where an element leaves its place empty, until the answer is called. */
export function showOwn(hole: HTMLElement, id: string, url: string) {
  holes.set(hole, {id, url, covered: false})
  // The panel slides in with all in it as wide as before.
  const panel = hole.closest('.panel') ?? hole, size = new ResizeObserver(tell)
  size.observe(hole)
  size.observe(panel)
  // In a narrow window it comes up from below, which changes no size.
  const slide = () => { tell(); if (panel.getAnimations().length) requestAnimationFrame(slide) }, slides = ['animationstart', 'transitionrun']
  for (const what of slides) panel.addEventListener(what, slide)
  slide()
  // The browser itself knows what lies over the hole: a menu, a window or a notice.
  const over = new IntersectionObserver(seen => { holes.get(hole)!.covered = !(seen.at(-1) as IntersectionObserverEntry & {isVisible: boolean}).isVisible; tell() }, {trackVisibility: true, delay: 100} as IntersectionObserverInit)
  // The lines between the parts of the panel reach a little over its edges.
  over.observe(hole.firstElementChild!)
  const moved = ['resize', 'theora-dpi']
  for (const what of moved) window.addEventListener(what, tell)
  return () => {
    size.disconnect()
    over.disconnect()
    for (const what of slides) panel.removeEventListener(what, slide)
    for (const what of moved) window.removeEventListener(what, tell)
    holes.delete(hole)
    // Another element can take its place at once.
    queueMicrotask(tell)
  }
}

// When the window gets the keyboard back from a page, the hole is told that it has the focus. Nobody went to it then.
let away = !document.hasFocus()
window.addEventListener('blur', () => { away = true })
window.addEventListener('focus', () => { setTimeout(() => { away = false }) })
/** The person went to the hole, so the keys go to its page. */
export const enterOwn = (id: string) => { if (!away) turnOwn(id, 'focus') }

const holeOf = (id: string) => [...holes].find(([, hole]) => hole.id === id)?.[0]
/** The keyboard is in the page or comes back from it, and the hole stands for it here: Tab goes on from there. */
function stand(id: string) {
  const was = away
  away = true
  holeOf(id)?.focus({preventScroll: true})
  away = was
}

/** What the app says of a page, by what it calls it. */
const hear: Record<string, (id: string, what: never, panel: ReturnType<typeof usePanel>) => void> = {
  state(id, now: State) {
    if (now.url === 'about:blank') return
    changeOwn(id, {...now, live: true, drawn: !!holeOf(id), gone: '', ...now.url !== ownPage(id).url && {note: undefined}})
    if (now.loading || now.failure) return
    // The panel keeps where the page is now, to read it again.
    const layout = readPage().layout!, item = layout.tabs.flatMap(tab => tab.panel?.items ?? []).find(item => own(item) === id), to = item && ownPath(readScreen(item).conversation, now.url, id)
    if (item && to !== item) settle(swapItem(layout, item, to!))
  },
  opened(id, {id: next, url}: {id: string; url: string}, panel) {
    const item = panel.items.concat(panel.low).find(item => own(item) === id)
    if (!item) return turnOwn(next, 'close')
    openers.set(next, id)
    changeOwn(next, {url, loading: true})
    panel.follow(ownPath(readScreen(item).conversation, url, next), id)
    if (own(shownTab(readPage().layout!).panel!.at) === next) turnOwn(next, 'focus')
  },
  closed(id, _: true, panel) {
    // The page that opened it goes on where the person was.
    const layout = readPage().layout!, {items = [], at = ''} = shownTab(layout).panel ?? {}, by = own(at) === id && items.find(item => own(item) === openers.get(id))
    if (by) settle(change(layout, {open: true, at: by}))
    panel.lost(item => own(item) === id)
  },
  gone: (id, gone: string) => changeOwn(id, {live: false, drawn: false, loading: false, gone}),
  /** One out of sight was shut, and opens again when the person comes back to it. */
  away: (id, _: true) => changeOwn(id, {live: false}),
  note: (id, note: Barred) => { if (note.what !== 'autoplay') changeOwn(id, {note}) },
  download: (id, file: Download) => changeOwn(id, {downloads: [...ownPage(id).downloads.filter(f => f.n !== file.n), file].sort((a, b) => a.n - b.n)}),
  /** The console loses the keyboard then, a little before or after this comes. When it keeps it, the person has already pressed something of it. */
  focused(id) {
    if (!document.hasFocus()) return stand(id)
    const lost = () => stand(id)
    window.addEventListener('blur', lost, {once: true})
    setTimeout(() => window.removeEventListener('blur', lost), 300)
  },
  left: stand,
  key(id, key: KeyboardEventInit & {code: string}) {
    const hole = holeOf(id);
    (hole ?? document.body).dispatchEvent(new KeyboardEvent('keydown', {...key, key: key.code.replace(/^(Key|Digit)/, '').toLowerCase(), bubbles: true, cancelable: true}))
    // The app took the keyboard for it from the page, which goes on with it when nothing here did.
    setTimeout(() => { if (hole && holes.has(hole) && document.activeElement === hole) turnOwn(id, 'focus') })
  },
  picture: (id, data: string) => waits.get(id)?.done(data),
  cleared: (id, site: string) => waits.get(id)?.done(site),
  wrong: (id, why: string) => waits.get(id)?.failed(new Error(why)),
}

/** Keeps the pages of the app and the panel together. */
export function useOwnPages(layout: Layout | undefined, panel: ReturnType<typeof usePanel>, app: boolean) {
  const heard = useEffectEvent((e: Event) => {
    const {id = '', wiped, ...what} = (e as CustomEvent).detail as {id?: string; wiped?: true}
    for (const [name, value] of Object.entries(what)) hear[name](id, value as never, panel)
    if (!wiped) return
    for (const [id, page] of pages) if (page.live) changeOwn(id, {live: false, drawn: false})
    waits.get('')?.done('')
    // The app closed all of them, also those in sight.
    told = ''
    tell()
  })
  useEffect(() => {
    if (!app) return
    window.addEventListener('theora-web', heard)
    return () => window.removeEventListener('theora-web', heard)
  }, [app])
  useEffect(() => {
    if (!app || !layout) return
    kept = [...new Set(layout.tabs.flatMap(tab => tab.panel?.items ?? []).map(own).filter(Boolean))]
    for (const id of pages.keys()) if (!kept.includes(id)) { pages.delete(id); openers.delete(id) }
    tell()
  }, [app, layout])
}

const failures: Record<string, string> = {
  'host-not-found': say('없는 주소입니다'), timeout: say('서버가 답하지 않습니다'), disconnected: say('인터넷에 연결되어 있지 않습니다'),
}
/** Why a page could not be shown, in words. */
export const failureOf = (url: string, failure: string) => failure.includes('certificate') ? say('인증서를 믿을 수 없습니다')
  : failures[failure] ?? (URL.canParse(url) && isLocal(url) ? say('이 주소에서 도는 서버가 없습니다') : say('서버에 연결할 수 없습니다'))
const permissions: Record<string, string> = {microphone: say('마이크'), camera: say('카메라'), geolocation: say('위치'), notifications: say('알림'), clipboard: say('클립보드 읽기'), 'multiple-downloads': say('여러 파일 받기')}
export const barredWords = ({kind, what}: Barred) => kind === 'console' ? say('이 콘솔의 주소라 막았습니다') : kind === 'window' ? say('페이지가 새 창을 열려고 했습니다')
  : kind === 'program' ? say('페이지가 다른 프로그램을 열려고 해서 막았습니다') + ' · ' + what.split(':')[0] + ':' : say('페이지가 쓰려고 해서 거절했습니다') + ' · ' + (permissions[what] ?? what)
