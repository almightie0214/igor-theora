import { useContext, useEffect, useRef, useState } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { keyOf as keyName, useActions } from './actions'
import { conversationEndpoint } from './api'
import { Icon, IconButton } from './icons'
import { asksOut, Leads, linesFor, nameOf, open } from './open'
import { openMenu, type Line } from './PointMenu'
import { JobControls } from './Sandbox'
import { connectScreen } from './screen'
import { hideSecrets, oneLine } from './Secret'
import { offerSelection } from './selection'
import { commandLines } from './shellMenu'
import { markOutput } from './terminalMarks'
import { copyAndSay, toast, toastFailure } from './Toast'
import { onTyped, typedFor, type Place } from './typing'
import type { Shells } from './useShells'
import { VisibleClock } from './VisibleClock'
import { WorkTime } from './Working'
import './terminal.css'
import { say } from './text'

const keys: [string, string, string][] = [['Esc', '\x1b', 'Esc'], ['Tab', '\t', 'Tab'], ['Ctrl', '', 'Ctrl'],
  ['←', '\x1b[D', say('왼쪽')], ['↑', '\x1b[A', say('위')], ['↓', '\x1b[B', say('아래')], ['→', '\x1b[C', say('오른쪽')]]

const css = (el: Element, name: string) => getComputedStyle(el).getPropertyValue(name).trim()
// The terminal draws its own scrollbar: the letters' colour in the strengths the page's bars have, as two hex digits after it.
const themeOf = (el: Element) => ({background: css(el, '--recess'), foreground: css(el, '--ink'), cursor: css(el, '--ink'),
  cursorAccent: css(el, '--recess'), selectionBackground: css(el, '--sel'),
  scrollbarSliderBackground: css(el, '--ink') + '2b', scrollbarSliderHoverBackground: css(el, '--ink') + '57', scrollbarSliderActiveBackground: css(el, '--ink') + '57'})

/** One tab's screen: xterm over the console's WebSocket. A read-only screen shows a command's output. */
function Screen({url, readOnly, phone, finding, closeFind, onEnd, shell, menu}: {
  url: string; readOnly: boolean; phone: boolean; finding: boolean; closeFind: () => void; onEnd: (why: string) => void
  shell: Place; /** What the menu offers after the words of the screen. */ menu: () => Promise<Line[][]>
}) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<XTerm>(null)
  const marks = useRef<ReturnType<typeof markOutput>>(null)
  const leads = useContext(Leads), latest = useRef({leads, onEnd, menu})
  latest.current = {leads, onEnd, menu}
  const [words, setWords] = useState('')
  const [at, setAt] = useState([0, 0])
  const send = useRef<(data: string) => void>(() => {})
  const ctrlNext = useRef(false)
  const [ctrl, setCtrl] = useState(false)
  const holdCtrl = (on: boolean) => { ctrlNext.current = on; setCtrl(on) }
  useEffect(() => {
    const host = box.current!
    const style = getComputedStyle(host), fontSize = parseFloat(style.fontSize) || 12
    // xterm's line height multiplies the font's own height; the view's CSS sets the row in pixels.
    const probe = host.appendChild(document.createElement('span'))
    probe.style.font = fontSize + 'px ' + style.fontFamily
    probe.textContent = 'W'
    const glyph = probe.getBoundingClientRect().height
    probe.remove()
    const screen = new XTerm({fontFamily: style.fontFamily, fontSize, lineHeight: glyph ? parseFloat(style.lineHeight) / glyph : 1.2, cursorBlink: !readOnly,
      disableStdin: readOnly, convertEol: readOnly, // a command prints to a pipe, where a line ends without a return
      cursorInactiveStyle: 'outline', theme: themeOf(host), scrollback: 5000})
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
    const recolor = new MutationObserver(() => { screen.options.theme = themeOf(host) })
    recolor.observe(document.documentElement, {attributes: true, attributeFilter: ['class']})
    // A command waits until the shell asks for one: its prompt stands, and nothing more comes. One that never shows a prompt gets it all the same.
    const began = performance.now()
    let due = 0, asks = false
    function put() {
      const command = !readOnly && typedFor(shell)
      if (!command) return
      // Each line would run as it comes, unless the shell tells what is pasted from what is typed.
      if (command.includes('\n') && !screen.modes.bracketedPasteMode) void copyAndSay(command, undefined, say('여러 줄이라 복사만 했습니다'))
      else { screen.paste(command); toast(say('터미널에 넣었습니다. Enter를 누르면 실행됩니다')) }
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
      data: (bytes, first) => { if (first) screen.reset(); screen.write(bytes, soon) },
      end: why => latest.current.onEnd(why),
      lost: why => screen.write('\r\n\x1b[2m[' + say('연결 끊김') + why + ' · ' + say('다시 연결하는 중') + ']\x1b[0m\r\n'),
    })
    send.current = data => {
      // The console reads a message of at most 1 MiB; a long paste goes in pieces.
      const bytes = new TextEncoder().encode(data)
      for (let i = 0; i < bytes.length; i += 64 << 10) line.send(bytes.subarray(i, i + (64 << 10)))
    }
    const entered = screen.onData(data => {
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
    if (!readOnly && !phone) screen.focus()
    const withdraw = offerSelection(() => screen.getSelection())
    return () => {
      withdraw()
      host.removeEventListener('contextmenu', rightButton, true)
      line.close()
      sized.disconnect()
      recolor.disconnect()
      typed()
      clearTimeout(due)
      entered.dispose()
      resized.dispose()
      drawn.dispose()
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
    {finding && <div className="tfind" role="search"><Icon name="search"/>
      <input autoFocus value={words} placeholder={say('찾기')} aria-label={say('터미널에서 찾기')}
        onChange={e => { setWords(e.target.value); if (marks.current) setAt(marks.current.find(e.target.value)) }}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing || e.key !== 'Enter' && e.key !== 'Escape') return
          e.preventDefault()
          if (e.key === 'Escape') closeFind()
          else step(e.shiftKey ? 1 : -1)
        }}/>
      <span role="status">{words && at.join('/')}</span>
      <IconButton name="up" label={say('이전 결과') + ' · Enter'} onClick={() => step(-1)}/>
      <IconButton name="down" label={say('다음 결과') + ' · Shift+Enter'} onClick={() => step(1)}/>
      <IconButton name="close" label={say('닫기')} onClick={closeFind}/></div>}
    <div className="term" ref={box} role="textbox" aria-label={readOnly ? say('명령 출력 · 읽기 전용') : say('터미널')} aria-multiline="true" aria-readonly={readOnly || undefined}/>
    {phone && <div className="keyrow" role="toolbar" aria-label={say('터미널 키')}>{keys.map(([label, seq, name]) =>
      <button key={name} title={name} aria-label={name} disabled={readOnly} {...seq ? {} : {'aria-pressed': ctrl}}
        onMouseDown={e => e.preventDefault()} onClick={() => { if (seq) send.current(seq); else holdCtrl(!ctrl); term.current?.focus() }}>{label}</button>)}</div>}
  </>
}

/** One shell of a conversation, or what one command of its assistant prints, which takes no words. */
export function TerminalView({conversation, run, shell, job, shells, phone, item}: {
  conversation: string; run: string; shell: number; job: number; shells?: Shells; phone: boolean
  /** Its place in the panel. */
  item: string
}) {
  const leads = useContext(Leads).files
  const menu = async (): Promise<Line[][]> => [[...!job && leads ? [{name: say('이름 바꾸기'), icon: 'pencil', run: () => leads.shells.rename(item)} satisfies Line] : [],
    {name: say('터미널에서 찾기'), icon: 'search', side: keyName('findOutput'), run: () => setFinding(true)}], job || !leads ? [] : await commandLines(conversation, leads.shells)]
  const [finding, setFinding] = useState(false)
  const [ended, setEnded] = useState('')
  const url = conversationEndpoint(conversation) + (job ? '/background/' + job : '/terminals/' + shell) + '/ws?run=' + encodeURIComponent(run)
  const command = shells?.jobs.find(j => j.n === job), own = shells?.shells.find(s => s.n === shell), why = own?.end || ended
  useActions({findOutput: () => setFinding(true)})
  return <div className="pbody flush terminal-view">
    {command && <VisibleClock active={!command.ended_at}><div className="fbar"><i className={'dot s6 ' + (!command.ended_at ? 'run pulse' : command.exit_code || command.stopped ? 'err' : 'ok')}/>
      <code className="what mono" title={hideSecrets(command.command)}>{oneLine(command.command)}</code>{!command.ended_at && <WorkTime since={command.started_at}/>}
      <JobControls conversation={conversation} job={command} run={run}/></div></VisibleClock>}
    <div className="screen"><Screen url={url} readOnly={!!job} phone={phone} finding={finding} closeFind={() => setFinding(false)} onEnd={setEnded} shell={{conversation, run, shell}} menu={menu}/></div>
    {why && <div className="tend"><i className={'dot s6 ' + ((job ? command?.exit_code || command?.stopped : own?.exit) ? 'err' : 'ok')}/>{why}
      {!job && <button type="button" className="btn" onClick={() => leads?.shells.restart(item)}><Icon name="refresh"/>{say('다시 시작')}</button>}</div>}
  </div>
}
