import { useContext, useEffect, useRef, useState } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { keyOf as keyName, useActions } from './actions'
import { conversationEndpoint } from './api'
import { ranComment } from './comments'
import { duration } from './detail'
import { FindBar } from './FindBar'
import { Icon } from './icons'
import { asksOut, Leads, linesFor, nameOf, open } from './open'
import { openMenu, openUnder, type Line } from './PointMenu'
import { JobControls } from './Sandbox'
import { connectScreen } from './screen'
import { hideSecrets, oneLine } from './Secret'
import { SelectBar } from './SelectBar'
import { offerSelection } from './selection'
import { lookNow, setLook, terminalSizes, watchPage } from './look'
import { commandLines } from './shellMenu'
import { followCommands, type Ran } from './terminalCommands'
import { markOutput } from './terminalMarks'
import { copyAndSay, toast, toastFailure } from './Toast'
import { busy, endErrand, errandOf, onTyped, sendErrand, typedFor, type Place } from './typing'
import type { Shells } from './useShells'
import { VisibleClock } from './VisibleClock'
import { WorkTime } from './Working'
import './terminal.css'
import { say } from './text'

const keys: [string, string, string][] = [['Esc', '\x1b', 'Esc'], ['Tab', '\t', 'Tab'], ['Ctrl', '', 'Ctrl'],
  ['←', '\x1b[D', say('왼쪽')], ['↑', '\x1b[A', say('위')], ['↓', '\x1b[B', say('아래')], ['→', '\x1b[C', say('오른쪽')]]

/** What the size of the letters is called while the settings have it, as those of the whole screen. */
const followed = say('설정을 따름')

/** Puts words of the screen in the next message: alone, with a comment, or with what the message then asks. */
type AddWords = (quote: string, text?: string, ask?: string) => void

const css = (el: Element, name: string) => getComputedStyle(el).getPropertyValue(name).trim()
// The terminal draws its own scrollbar: the letters' colour in the strengths the page's bars have, as two hex digits after it.
const themeOf = (el: Element) => ({background: css(el, '--recess'), foreground: css(el, '--ink'), cursor: css(el, '--ink'),
  cursorAccent: css(el, '--recess'), selectionBackground: css(el, '--sel'),
  scrollbarSliderBackground: css(el, '--ink') + '2b', scrollbarSliderHoverBackground: css(el, '--ink') + '57', scrollbarSliderActiveBackground: css(el, '--ink') + '57'})

/** The letters the view's CSS asks for. xterm's line height multiplies the font's own height; the CSS sets the row in pixels. */
function lettersOf(host: HTMLElement) {
  const style = getComputedStyle(host), fontSize = parseFloat(style.fontSize) || 12
  const probe = host.appendChild(document.createElement('span'))
  probe.style.font = fontSize + 'px ' + style.fontFamily
  probe.textContent = 'W'
  const glyph = probe.getBoundingClientRect().height
  probe.remove()
  return {fontFamily: style.fontFamily, fontSize, lineHeight: glyph ? parseFloat(style.lineHeight) / glyph : 1.2}
}

/** One tab's screen: xterm over the console's WebSocket. A read-only screen shows a command's output. */
function Screen({url, readOnly, phone, finding, closeFind, onEnd, shell, menu, add}: {
  url: string; readOnly: boolean; phone: boolean; finding: boolean; closeFind: () => void; onEnd: (why: string) => void
  shell: Place; /** What the menu offers after the words of the screen. */ menu: () => Promise<Line[][]>
  add: AddWords
}) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<XTerm>(null)
  const marks = useRef<ReturnType<typeof markOutput>>(null)
  const leads = useContext(Leads), latest = useRef({leads, onEnd, menu, add})
  latest.current = {leads, onEnd, menu, add}
  const [picked, setPicked] = useState<{quote: string; left: number; top: number}>()
  const [words, setWords] = useState('')
  const [at, setAt] = useState([0, 0])
  const send = useRef<(data: string) => void>(() => {})
  const ctrlNext = useRef(false)
  const [ctrl, setCtrl] = useState(false)
  const holdCtrl = (on: boolean) => { ctrlNext.current = on; setCtrl(on) }
  useEffect(() => {
    const host = box.current!
    const screen = new XTerm({...lettersOf(host), cursorBlink: !readOnly,
      allowProposedApi: true, // for what is drawn beside a command
      disableStdin: readOnly, convertEol: readOnly, // a command prints to a pipe, where a line ends without a return
      cursorInactiveStyle: 'outline', theme: themeOf(host), minimumContrastRatio: 4.5, scrollback: 5000})
    const fit = new FitAddon()
    screen.loadAddon(fit)
    screen.open(host)
    term.current = screen
    marks.current = markOutput(screen, (e, link) => { if (e.button !== 2) open(link, latest.current.leads, asksOut(e)) })
    const rightButton = async (e: MouseEvent) => {
      const at = {x: e.clientX, y: e.clientY}, link = marks.current?.linkAt(at), words = screen.getSelection()
      e.preventDefault()
      e.stopPropagation()
      if (link) return openMenu(hideSecrets(nameOf(link)), at, linesFor(link, latest.current.leads))
      const own: Line[] = words ? [{name: say('복사'), icon: 'copy', run: () => copyAndSay(words)}] : []
      if (!readOnly) own.push({name: say('붙여넣기'), icon: 'paste', run: () => navigator.clipboard.readText().then(text => screen.paste(text), () => toastFailure(new Error(say('클립보드를 읽을 수 없습니다. Ctrl+V로 붙여 넣으세요'))))})
      openMenu(readOnly ? say('명령 출력 · 읽기 전용') : say('터미널'), at, [own, ...await latest.current.menu()])
    }
    host.addEventListener('contextmenu', rightButton, true)
    const commands = followCommands(screen, (ran, dot) => openUnder(dot, oneLine(ran.command), [[
      {name: say('명령 복사'), icon: 'copy', run: () => copyAndSay(ran.command)}, {name: say('출력 복사'), icon: 'copy', run: () => copyAndSay(ran.output())},
      {name: say('다시 넣기'), icon: 'term', run: () => latest.current.leads.files?.shells.put(ran.command)}]],
      [say('종료 코드 {code}', {code: ran.exit}), ran.ms !== undefined && (ran.ms < 10_000 ? say('{seconds}초', {seconds: (ran.ms / 1000).toFixed(1)}) : duration(ran.ms))].filter(Boolean).join(' · ')),
      // The words can hold a secret, so sending them is left to the person.
      ran => latest.current.add(ranComment(ran).quote, '', say('이 명령이 왜 실패했는지 봐 줘')),
      {began: command => { const errand = !replaying && errandOf(shell); if (errand && !errand.began) Object.assign(errand, {command, began: true}) },
        ended: ran => { if (!replaying) comeBack(ran) }})
    // What the console kept is drawn again first. It can hold older runs of the same command.
    let replaying = false
    function comeBack(ran?: Ran) {
      const errand = errandOf(shell)
      if (!ran || ran.command !== errand?.command) return
      endErrand(shell)
      errand.ended(ran)
    }
    function again() {
      const errand = errandOf(shell), running = commands.running()
      replaying = false
      if (errand && !errand.began && running) Object.assign(errand, {command: running, began: true})
      if (errand && running !== errand.command) comeBack(commands.last(errand.command))
    }
    screen.attachCustomKeyEventHandler(e => {
      if (!e.ctrlKey || e.shiftKey || e.altKey || e.key !== 'ArrowUp' && e.key !== 'ArrowDown' || !commands.any() || screen.buffer.active.type === 'alternate') return true
      e.preventDefault()
      if (e.type === 'keydown') commands.step(e.key === 'ArrowUp' ? -1 : 1)
      return false
    })
    const picks = [screen.onSelectionChange(pick), screen.onRender(() => { if (over) pick() })]
    let over = false
    /** The bar stands over the first of the selected rows, or under the last when there is no room, and goes with them. */
    function pick() {
      const range = screen.getSelectionPosition(), quote = hideSecrets(screen.getSelection()).trim()
      const top = screen.buffer.active.viewportY, first = range && range.start.y - top, last = range && range.end.y - top
      over = !!quote
      if (!quote || first! >= screen.rows || last! < 0) return setPicked(undefined)
      const cells = host.querySelector('.xterm-screen')!.getBoundingClientRect(), box = host.getBoundingClientRect(), row = cells.height / screen.rows, y = cells.top - box.top
      const above = y + first! * row - 40, left = Math.max(140, Math.min(box.width - 140, cells.left - box.left + (first === last ? (range!.start.x + range!.end.x) / 2 : screen.cols / 2) * cells.width / screen.cols))
      const next = {quote, left, top: above > 4 ? above : Math.min(y + (last! + 1) * row + 6, box.height - 44)}
      setPicked(was => JSON.stringify(was) === JSON.stringify(next) ? was : next)
    }
    let drawnIn = JSON.stringify(lettersOf(host))
    const unwatch = watchPage(() => {
      const letters = lettersOf(host)
      screen.options.theme = themeOf(host)
      if (JSON.stringify(letters) === drawnIn) return
      drawnIn = JSON.stringify(letters)
      Object.assign(screen.options, letters)
      // Other rows and columns fit now, which the shell hears as when the window changes.
      if (host.clientWidth) fit.fit()
    })
    // A command waits until the shell asks for one: its prompt stands, and nothing more comes. One that never shows a prompt gets it all the same.
    const began = performance.now()
    let due = 0, asks = false
    function put() {
      const typed = !readOnly && typedFor(shell)
      if (!typed) return
      const {command, run, told = say('터미널에 넣었습니다. Enter를 누르면 실행됩니다')} = typed, before = commands.typed()
      // Each line would run as it comes, unless the shell tells what is pasted from what is typed.
      if (command.includes('\n') && !screen.modes.bracketedPasteMode) {
        if (!run) return void copyAndSay(command, undefined, say('여러 줄이라 복사만 했습니다'))
        run.back()
        return toast(say('이 셸은 여러 줄을 한꺼번에 받지 못합니다. 한 줄로 고쳐 실행하세요'))
      }
      // What the person began to type in the shell would run with it.
      if (run && before) return run.elsewhere()
      screen.paste(command)
      if (!run) return toast(told)
      if (before === undefined) toast(say('끝난 것을 알리지 않는 셸 · 출력은 긁어 붙이세요'))
      else sendErrand(shell, {command, ended: run.ended})
      send.current('\r')
    }
    const soon = () => {
      clearTimeout(due)
      if (!asks) due = window.setTimeout(() => {
        asks = screen.buffer.active.cursorX > 0 || performance.now() - began > 5000
        if (asks) put(); else soon()
      }, 300)
    }
    const typed = onTyped(() => { if (asks) put() })
    const line = connectScreen(url, {
      opened: () => { if (!readOnly) line.send(JSON.stringify({cols: screen.cols, rows: screen.rows})) },
      data: (bytes, first) => {
        if (first) { replaying = true; commands.clear(); screen.reset() }
        screen.write(bytes, () => { if (first) again(); soon() })
      },
      end: why => { endErrand(shell); typedFor(shell)?.run?.back(); latest.current.onEnd(why) },
      lost: why => screen.write('\r\n\x1b[2m[' + say('연결 끊김') + why + ' · ' + say('다시 연결하는 중') + ']\x1b[0m\r\n'),
    })
    send.current = data => {
      // The console reads a message of at most 1 MiB; a long paste goes in pieces.
      const bytes = new TextEncoder().encode(data)
      for (let i = 0; i < bytes.length; i += 64 << 10) line.send(bytes.subarray(i, i + (64 << 10)))
    }
    const entered = screen.onData(data => {
      commands.leave()
      // The phone's Ctrl key applies to the next letter typed.
      if (ctrlNext.current && data.length === 1) {
        holdCtrl(false)
        data = String.fromCharCode(data.toUpperCase().charCodeAt(0) & 31)
      }
      send.current(data)
    })
    const resized = screen.onResize(({cols, rows}) => { if (!readOnly) line.send(JSON.stringify({cols, rows})) })
    const sized = new ResizeObserver(() => { if (host.clientWidth) fit.fit() })
    sized.observe(host)
    // Cells have a size only once xterm has drawn, after the observer's first call.
    const drawn = screen.onRender(() => { drawn.dispose(); if (host.clientWidth) fit.fit() })
    if (!readOnly && !phone && !busy(shell)) screen.focus()
    const withdraw = offerSelection(() => hideSecrets(screen.getSelection()))
    return () => {
      withdraw()
      host.removeEventListener('contextmenu', rightButton, true)
      line.close()
      sized.disconnect()
      unwatch()
      typed()
      clearTimeout(due)
      entered.dispose()
      resized.dispose()
      drawn.dispose()
      for (const part of picks) part.dispose()
      commands.dispose()
      marks.current?.dispose()
      screen.dispose()
      marks.current = term.current = null
    }
  }, [url, readOnly, phone]) // The address names the shell.
  useEffect(() => {
    if (!finding) return
    // A command can print without a pause: count again at most five times a second.
    let due = 0
    const printed = term.current!.onWriteParsed(() => {
      due ||= window.setTimeout(() => { due = 0; if (marks.current) setAt(marks.current.again()) }, 200)
    })
    return () => {
      printed.dispose()
      clearTimeout(due)
      marks.current?.find('')
      setWords('')
      term.current?.focus()
    }
  }, [finding])
  const step = (by: number) => { if (marks.current) setAt(marks.current.step(by)) }
  return <>
    {finding && <FindBar label={say('터미널에서 찾기')} words={words} change={words => { setWords(words); if (marks.current) setAt(marks.current.find(words)) }}
      status={words && at.join('/')} enter={-1} step={step} close={closeFind}/>}
    <div className="term" ref={box} role="textbox" aria-label={readOnly ? say('명령 출력 · 읽기 전용') : say('터미널')} aria-multiline="true" aria-readonly={readOnly || undefined}/>
    {picked && <SelectBar key={picked.quote} place={picked} close={() => term.current?.clearSelection()} add={text => { add(picked.quote, text); term.current?.clearSelection() }}>
      <button type="button" className="btn" onClick={() => { add(picked.quote, '', say('이 오류를 고쳐 줘')); term.current?.clearSelection() }}><Icon name="pencil"/>{say('고쳐 달라고 하기')}</button></SelectBar>}
    {phone && <div className="keyrow" role="toolbar" aria-label={say('터미널 키')}>{keys.map(([label, seq, name]) =>
      <button key={name} title={name} aria-label={name} disabled={readOnly} {...seq ? {} : {'aria-pressed': ctrl}}
        onMouseDown={e => e.preventDefault()} onClick={() => { if (seq) send.current(seq); else holdCtrl(!ctrl); term.current?.focus() }}>{label}</button>)}</div>}
  </>
}

/** One shell of a conversation, or what one command of its assistant prints, which takes no words. */
export function TerminalView({conversation, run, shell, job, shells, phone, item, add}: {
  conversation: string; run: string; shell: number; job: number; shells?: Shells; phone: boolean
  /** Its place in the panel. */
  item: string
  add: AddWords
}) {
  const leads = useContext(Leads).files
  const menu = async (): Promise<Line[][]> => [[...!job && leads ? [{name: say('이름 바꾸기'), icon: 'pencil', run: () => leads.shells.rename(item)} satisfies Line] : [],
    {name: say('터미널에서 찾기'), icon: 'search', side: keyName('findOutput'), run: () => setFinding(true)},
    {name: say('글자 크기'), side: (lookNow().terminal || followed) + ' ›', run: at => openMenu(say('글자 크기'), at, [[0, ...terminalSizes].map(terminal =>
      ({name: terminal ? String(terminal) : followed, chosen: terminal === lookNow().terminal, run: () => setLook({terminal})}))])}], job || !leads ? [] : await commandLines(conversation, leads.shells)]
  const [finding, setFinding] = useState(false)
  const [ended, setEnded] = useState('')
  const url = conversationEndpoint(conversation) + (job ? '/background/' + job : '/terminals/' + shell) + '/ws?run=' + encodeURIComponent(run)
  const command = shells?.jobs.find(j => j.n === job), own = shells?.shells.find(s => s.n === shell), why = own?.end || ended
  useActions({findOutput: () => setFinding(true)})
  return <div className="pbody flush terminal-view">
    {command && <VisibleClock active={!command.ended_at}><div className="fbar"><i className={'dot s6 ' + (!command.ended_at ? 'run pulse' : command.exit_code || command.stopped ? 'err' : 'ok')}/>
      <code className="what mono" title={hideSecrets(command.command)}>{oneLine(command.command)}</code>{!command.ended_at && <WorkTime since={command.started_at}/>}
      <JobControls conversation={conversation} job={command} run={run}/></div></VisibleClock>}
    <div className="screen"><Screen url={url} readOnly={!!job} phone={phone} finding={finding} closeFind={() => setFinding(false)} onEnd={setEnded} shell={{conversation, run, shell}} menu={menu} add={add}/></div>
    {why && <div className="tend"><i className={'dot s6 ' + ((job ? command?.exit_code || command?.stopped : own?.exit) ? 'err' : 'ok')}/>{why}
      {!job && <button type="button" className="btn" onClick={() => leads?.shells.restart(item)}><Icon name="refresh"/>{say('다시 시작')}</button>}</div>}
  </div>
}
