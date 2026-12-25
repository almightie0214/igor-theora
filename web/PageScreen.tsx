import { useEffect, useRef } from 'react'
import { copyLater } from './icons'
import type { PageState, Picked } from './pages'
import type { Point } from './menu'
import { openMenu } from './PointMenu'
import { connectScreen } from './screen'
import { say } from './text'
import { toast, toastFailure } from './Toast'

/** What the console says of a page beside its pictures. */
interface Told {
  page?: PageState
  copied?: string
  /** Where what the person types goes, with no height when nothing takes it. */
  field?: {x: number; y: number; height: number}
  /** Where the model did something. */
  pressed?: {x: number; y: number}
  /** What the person points at while they pick, what they picked, and why nothing came of it. */
  under?: {x: number; y: number; width: number; height: number}; picked?: Picked; wrong?: string
  /** What a select offers, which the browser cannot show here itself. */
  list?: {x: number; y: number; options: {text: string; off?: boolean; chosen?: boolean}[]}
}

const heldOf = (e: MouseEvent | KeyboardEvent | WheelEvent) => (e.altKey ? 1 : 0) + (e.ctrlKey ? 2 : 0) + (e.metaKey ? 4 : 0) + (e.shiftKey ? 8 : 0)
const buttons = ['left', 'middle']
// What a phone's keys delete says so only while there is something to delete.
const rest = ' '

/** The picture of a page, and what the person does on it, over the console's WebSocket. */
export function PageScreen({url, name, width = 0, phone, picking, show, picked, lost, ended, menu}: {
  url: string; name: string; /** What the page was given, 0 for all of the room. */ width?: number; phone: boolean
  /** What the person presses is picked, and does not get to the page. */ picking: boolean; picked: (found: Picked) => void
  show: (page: PageState) => void; lost: (lost: boolean) => void; ended: () => void; menu: (at: Point) => void
}) {
  const box = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), keys = useRef<HTMLTextAreaElement>(null), spot = useRef<HTMLElement>(null), outline = useRef<HTMLElement>(null)
  const latest = useRef({picking, show, picked, lost, ended, menu})
  latest.current = {picking, show, picked, lost, ended, menu}
  useEffect(() => { outline.current!.hidden = true }, [picking])
  useEffect(() => {
    const host = box.current!, picture = canvas.current!, field = keys.current!, paint = picture.getContext('2d')!
    // The size of the page in the picture, which is another than that of the picture.
    let page = {width: 0, height: 0}, copied: ((words: string) => void) | undefined, tapped = 0
    const line = connectScreen(url, {
      opened: () => { latest.current.lost(false); fit() },
      data: bytes => void draw(bytes),
      told: tell,
      end: () => latest.current.ended(),
      lost: () => latest.current.lost(true),
    })
    const act = (what: string, how: object = {}) => line.send(JSON.stringify({do: what, ...how}))
    function fit() {
      const {paddingLeft, paddingTop} = getComputedStyle(host), wide = host.clientWidth - 2 * parseFloat(paddingLeft), high = host.clientHeight - 2 * parseFloat(paddingTop)
      if (wide > 0 && high > 0) act('fit', {box: {width: wide, height: high, scale: devicePixelRatio, touch: phone}})
    }
    async function draw(bytes: Uint8Array<ArrayBuffer>) {
      try {
        const head = new DataView(bytes.buffer, bytes.byteOffset), image = await createImageBitmap(new Blob([bytes.subarray(4)], {type: 'image/jpeg'}))
        page = {width: head.getUint16(0), height: head.getUint16(2)}
        if (picture.width !== image.width || picture.height !== image.height) Object.assign(picture, {width: image.width, height: image.height})
        paint.drawImage(image, 0, 0)
        image.close()
      } finally { act('drawn') }
    }
    /** From a place on the page to one in the box, and how much larger the picture is than the page. */
    function placed(x: number, y: number) {
      const shown = picture.getBoundingClientRect(), all = host.getBoundingClientRect(), by = page.width ? shown.width / page.width : 1
      return {x: shown.left + x * by, y: shown.top + y * by, left: shown.left - all.left + x * by, top: shown.top - all.top + y * by, by}
    }
    const on = (e: MouseEvent) => {
      const {left, top, width, height} = picture.getBoundingClientRect()
      return {x: (e.clientX - left) * page.width / (width || 1), y: (e.clientY - top) * page.height / (height || 1), held: heldOf(e)}
    }
    function tell(told: Told) {
      if (told.page) latest.current.show(told.page)
      if (told.copied !== undefined) copied?.(told.copied)
      if (told.field) {
        // The letters under way show in the page. The box for them only tells the system where they are.
        const {left, top, by} = placed(told.field.x, told.field.y)
        Object.assign(field.style, {left: left + 'px', top: top + 'px', height: Math.max(16, told.field.height * by) + 'px'})
        // The keys of a phone come and go with it, but only when the person touched something.
        if (phone && performance.now() - tapped < 1500) { if (told.field.height) field.focus({preventScroll: true}); else field.blur() }
      }
      if (told.pressed) {
        const {left, top} = placed(told.pressed.x, told.pressed.y), still = matchMedia('(prefers-reduced-motion: reduce)').matches
        Object.assign(spot.current!.style, {left: left + 'px', top: top + 'px'})
        spot.current!.animate([{opacity: 1, scale: still ? 1 : 1.8}, {opacity: 1, scale: 1, offset: .3}, {opacity: 1, scale: 1, offset: .7}, {opacity: 0, scale: 1}], 1200)
      }
      if (told.under && latest.current.picking) {
        const {left, top, by} = placed(told.under.x, told.under.y)
        outline.current!.hidden = false
        Object.assign(outline.current!.style, {left: left + 'px', top: top + 'px', width: told.under.width * by + 'px', height: told.under.height * by + 'px'})
      }
      if (told.picked) latest.current.picked(told.picked)
      if (told.wrong) toast(told.wrong)
      if (told.list) {
        const {x, y} = placed(told.list.x, told.list.y)
        openMenu(say('고르기'), {x, y}, [told.list.options.map(({text, off, chosen}, n) => ({name: text || ' ', chosen, off, run: () => { act('choose', {n}); field.focus({preventScroll: true}) }}))])
      }
    }
    // Only the last place in each picture of this screen counts.
    let due = 0, moved: object | undefined, rolled = {dx: 0, dy: 0}, where: ReturnType<typeof on> | undefined
    const soon = () => {
      due ||= requestAnimationFrame(() => {
        due = 0
        if (moved) act(latest.current.picking ? 'point' : 'move', moved)
        if (rolled.dx || rolled.dy) act('wheel', {...where, ...rolled})
        moved = undefined
        rolled = {dx: 0, dy: 0}
      })
    }
    const roll = (e: MouseEvent, dx: number, dy: number) => {
      where = {...on(e), held: 0}
      outline.current!.hidden = true
      rolled = {dx: rolled.dx + dx, dy: rolled.dy + dy}
      soon()
    }
    let finger: {x: number; y: number} | undefined, down = ''
    const events = new AbortController(), {signal} = events
    const listen = <K extends keyof HTMLElementEventMap>(at: HTMLElement | Window, kind: K, act: (e: HTMLElementEventMap[K]) => void) => at.addEventListener(kind, act as EventListener, {signal, passive: false})
    listen(picture, 'mousedown', e => {
      e.preventDefault()
      if (!buttons[e.button]) return
      if (latest.current.picking) return e.button ? undefined : act('pick', on(e))
      down = buttons[e.button]
      tapped = performance.now()
      if (!phone) field.focus({preventScroll: true})
      act('down', {...on(e), button: down, buttons: e.buttons, clicks: e.detail})
    })
    listen(window, 'mouseup', e => {
      if (!down || buttons[e.button] !== down) return
      act('up', {...on(e), button: down, buttons: e.buttons, clicks: e.detail})
      down = ''
    })
    listen(window, 'mousemove', e => {
      if (!down && e.target !== picture) return
      moved = {...on(e), button: down || 'none', buttons: e.buttons}
      soon()
    })
    listen(picture, 'wheel', e => {
      if (e.ctrlKey) return
      e.preventDefault()
      const by = e.deltaMode ? 40 : 1
      roll(e, e.deltaX * by, e.deltaY * by)
    })
    // A finger that moves rolls the page. One that only touches is a press, which the browser tells of as such.
    listen(picture, 'pointerdown', e => { finger = e.pointerType === 'touch' && e.isPrimary ? {x: e.clientX, y: e.clientY} : undefined })
    listen(picture, 'pointermove', e => {
      if (!finger || !e.isPrimary || e.pointerType !== 'touch') return
      const {width} = picture.getBoundingClientRect(), by = page.width / (width || 1)
      roll(e, (finger.x - e.clientX) * by, (finger.y - e.clientY) * by)
      finger = {x: e.clientX, y: e.clientY}
    })
    for (const kind of ['pointerup', 'pointercancel'] as const) listen(picture, kind, () => { finger = undefined })
    listen(picture, 'contextmenu', e => { e.preventDefault(); e.stopPropagation(); latest.current.menu({x: e.clientX, y: e.clientY}) })

    const key = (e: KeyboardEvent, text = '') => ({key: e.key, code: e.code, number: e.keyCode, held: e.getModifierState('AltGraph') ? 0 : heldOf(e), again: e.repeat, text})
    const pressKey = (name: string, number: number, text = '') => { for (const what of ['key', 'keyup']) act(what, {key: name, code: name, number, text: what === 'key' ? text : ''}) }
    listen(field, 'keydown', e => {
      if (e.isComposing || e.keyCode === 229) return
      const command = (e.ctrlKey || e.metaKey) && !e.getModifierState('AltGraph')
      if (command && e.code === 'KeyV') return // It comes as what is pasted.
      e.preventDefault()
      if (command && (e.code === 'KeyC' || e.code === 'KeyX')) {
        // The page has a clipboard of its own. What it selects goes to the person's.
        void copyLater(new Promise<string>((done, none) => { copied = words => words ? done(words) : none(); setTimeout(none, 2000) })).catch(e => { if (e) toastFailure(e) })
        act('copy')
      }
      act('key', key(e, command || e.altKey && !e.getModifierState('AltGraph') ? '' : e.key === 'Enter' ? '\r' : e.key.length === 1 ? e.key : ''))
    })
    listen(field, 'keyup', e => { if (!e.isComposing && e.keyCode !== 229) act('keyup', key(e)) })
    const again = () => { field.value = rest; field.setSelectionRange(1, 1) }
    listen(field, 'compositionupdate', e => act('compose', {text: e.data}))
    listen(field, 'compositionend', e => { act('text', {text: e.data}); again() })
    listen(field, 'input', event => {
      const e = event as InputEvent
      if (e.isComposing || e.inputType === 'insertCompositionText') return
      if (e.inputType.startsWith('delete')) pressKey('Backspace', 8)
      else if (/^insert(LineBreak|Paragraph)$/.test(e.inputType)) pressKey('Enter', 13, '\r')
      else if (e.data) act('text', {text: e.data})
      again()
    })
    listen(field, 'paste', e => {
      e.preventDefault()
      const text = e.clipboardData?.getData('text/plain')
      if (text) act('text', {text: text.slice(0, 200_000)})
    })
    listen(field, 'focus', again)

    const sized = new ResizeObserver(fit)
    sized.observe(host)
    return () => {
      events.abort()
      sized.disconnect()
      cancelAnimationFrame(due)
      line.close()
    }
  }, [url, phone])
  return <div className={'page-screen' + (width ? ' given' : '') + (picking ? ' picking' : '')} ref={box}>
    <canvas ref={canvas} role="img" aria-label={name} style={width ? {width} : undefined}/>
    <textarea ref={keys} aria-label={say('페이지에 글 넣기')} autoComplete="off" autoCorrect="off" autoCapitalize="off" spellCheck={false} tabIndex={0}/>
    <i className="pressed" ref={spot}/><i className="under" hidden ref={outline}/>
  </div>
}
