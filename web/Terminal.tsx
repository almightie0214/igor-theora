import { JobControls, type Job } from './Sandbox'
import { useEffect, useRef, useState } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { tip, useActions } from './actions'
import { conversationEndpoint, errorText, request } from './api'
import { outside } from './FileLink'
import { ErrorBand } from './Panel'
import { Icon, IconButton } from './icons'
import { SureButton } from './Modal'
import { offerSelection } from './selection'
import { markOutput, type Pressed } from './terminalMarks'
import { useRead } from './useRead'
import './terminal.css'
import { say } from './text'

/** busy: something it started still runs. end: why the shell ended, with its exit code when that is not 0. */
interface Shell { n: number; name: string; busy?: boolean; end?: string; exit?: number }
/** GET /api/conversations/{id}/terminals. run is the console run the numbers are from. */
interface Terminals { tabs: Shell[]; background: Job[]; run: string }
/** The open tab: a shell by its number, or a background command's read-only output by its number. */
export interface TerminalChoice { shell: number; job: number }

const keys: [string, string, string][] = [['Esc', '\x1b', 'Esc'], ['Tab', '\t', 'Tab'], ['Ctrl', '', 'Ctrl'],
  ['←', '\x1b[D', say('왼쪽')], ['↑', '\x1b[A', say('위')], ['↓', '\x1b[B', say('아래')], ['→', '\x1b[C', say('오른쪽')]]

const css = (el: Element, name: string) => getComputedStyle(el).getPropertyValue(name).trim()
const themeOf = (el: Element) => ({background: css(el, '--recess'), foreground: css(el, '--ink'), cursor: css(el, '--ink'),
  cursorAccent: css(el, '--recess'), selectionBackground: css(el, '--sel')})

/** One tab's screen: xterm over the console's WebSocket. A read-only screen shows a background command's output. */
function Screen({url, readOnly, phone, finding, closeFind, press, onEnd}: {
  url: string; readOnly: boolean; phone: boolean; finding: boolean; closeFind: () => void
  press: (e: MouseEvent, link: Pressed) => void; onEnd: (why: string) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<XTerm>(null)
  const marks = useRef<ReturnType<typeof markOutput>>(null)
  const latest = useRef({press, onEnd})
  latest.current = {press, onEnd}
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
      disableStdin: readOnly, cursorInactiveStyle: 'outline', theme: themeOf(host), scrollback: 5000})
    const fit = new FitAddon()
    screen.loadAddon(fit)
    screen.open(host)
    term.current = screen
    marks.current = markOutput(screen, (e, link) => latest.current.press(e, link))
    const recolor = new MutationObserver(() => { screen.options.theme = themeOf(host) })
    recolor.observe(document.documentElement, {attributes: true, attributeFilter: ['class']})
    let socket: WebSocket, stopped = false, ended = false, retry = 0, delay = 250
    const open = () => socket?.readyState === WebSocket.OPEN
    send.current = data => {
      if (!open()) return
      // The console reads a message of at most 1 MiB; a long paste goes in pieces.
      const bytes = new TextEncoder().encode(data)
      for (let i = 0; i < bytes.length; i += 64 << 10) socket.send(bytes.subarray(i, i + (64 << 10)))
    }
    const connect = () => {
      let first = true
      clearTimeout(retry)
      socket = new WebSocket(location.origin.replace(/^http/, 'ws') + url)
      socket.binaryType = 'arraybuffer'
      socket.onopen = () => { delay = 250; if (!readOnly) socket.send(JSON.stringify({cols: screen.cols, rows: screen.rows})) }
      socket.onmessage = e => {
        if (typeof e.data === 'string') {
          ended = true
          latest.current.onEnd(JSON.parse(e.data).end)
          return
        }
        // Each connection starts with the output the console kept.
        if (first) { screen.reset(); first = false }
        screen.write(new Uint8Array(e.data))
      }
      socket.onclose = e => {
        if (stopped || ended) return
        if (e.code === 1013) return connect() // fell behind the output: read the kept output again
        // A phone drops its connection while asleep. The shell still runs until it ends: attach
        // again, waiting longer each time, and read the output the console kept.
        if (delay === 250) screen.write('\r\n\x1b[2m[' + say('연결 끊김') + (e.reason ? ': ' + e.reason : e.code === 1006 ? '' : ' ' + e.code) + ' · ' + say('다시 연결하는 중') + ']\x1b[0m\r\n')
        retry = window.setTimeout(connect, delay)
        delay = Math.min(delay * 2, 10000)
      }
    }
    connect()
    const shown = () => { if (document.visibilityState === 'visible' && !stopped && !ended && socket.readyState === WebSocket.CLOSED) connect() }
    document.addEventListener('visibilitychange', shown)
    const typed = screen.onData(data => {
      // The phone's Ctrl key applies to the next letter typed.
      if (ctrlNext.current && data.length === 1) {
        holdCtrl(false)
        data = String.fromCharCode(data.toUpperCase().charCodeAt(0) & 31)
      }
      send.current(data)
    })
    const resized = screen.onResize(({cols, rows}) => { if (open() && !readOnly) socket.send(JSON.stringify({cols, rows})) })
    const sized = new ResizeObserver(() => { if (host.clientWidth) fit.fit() })
    sized.observe(host)
    // Cells have a size only once xterm has drawn, after the observer's first call.
    const drawn = screen.onRender(() => { drawn.dispose(); if (host.clientWidth) fit.fit() })
    if (!readOnly && !phone) screen.focus()
    const withdraw = offerSelection(() => screen.getSelection())
    return () => {
      withdraw()
      stopped = true
      clearTimeout(retry)
      document.removeEventListener('visibilitychange', shown)
      socket.close()
      sized.disconnect()
      recolor.disconnect()
      typed.dispose()
      resized.dispose()
      drawn.dispose()
      marks.current?.dispose()
      screen.dispose()
      marks.current = term.current = null
    }
  }, [url, readOnly, phone])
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
    <div className="term" ref={box} role="textbox" aria-label={readOnly ? say('백그라운드 명령 출력 · 읽기 전용') : say('터미널')} aria-multiline="true" aria-readonly={readOnly || undefined}/>
    {phone && <div className="keyrow" role="toolbar" aria-label={say('터미널 키')}>{keys.map(([label, seq, name]) =>
      <button key={name} title={name} aria-label={name} disabled={readOnly} {...seq ? {} : {'aria-pressed': ctrl}}
        onMouseDown={e => e.preventDefault()} onClick={() => { if (seq) send.current(seq); else holdCtrl(!ctrl); term.current?.focus() }}>{label}</button>)}</div>}
  </>
}

/** §8 the panel's terminal view: the conversation's shells, then its background commands' output, read-only. */
export function TerminalView({conversation, version, choice, choose, openFile, canReveal, phone}: {
  conversation: string; version: string; choice: TerminalChoice; choose: (c: TerminalChoice) => void
  openFile: (path: string, line?: number) => void; canReveal?: boolean; phone: boolean
}) {
  const endpoint = conversationEndpoint(conversation) + '/terminals'
  const [changed, setChanged] = useState(0)
  const list = useRead<Terminals>(endpoint, version + '/' + changed)
  const [error, setError] = useState('')
  const [finding, setFinding] = useState(false)
  const [ended, setEnded] = useState({url: '', why: ''})
  const opening = useRef(false)
  const shells = list?.data?.tabs || [], jobs = list?.data?.background || []
  // A restarted console numbers its tabs from 1 again. The view keeps the run of the first
  // list it read, so the console ends the open screen, until the person picks a tab of the new run.
  const live = list?.data?.run || ''
  const [attached, setAttached] = useState('')
  if (!attached && live) setAttached(live)
  const run = attached || live
  const restarted = !!attached && !!live && attached !== live
  const pick = (c: TerminalChoice) => { setAttached(live); setFinding(false); choose(c) }
  const job = jobs.find(j => j.n === choice.job)
  const shell = job ? undefined : shells.find(s => s.n === choice.shell) || shells[0]
  const create = async () => {
    if (opening.current) return
    opening.current = true
    setError('')
    try {
      const tab = await request<Shell>(endpoint, {cols: 100, rows: 30})
      setChanged(v => v + 1)
      pick({shell: tab.n, job: 0})
      return true
    } catch (e) { setError(errorText(e)) }
    finally { opening.current = false }
  }
  // The view always has a shell to type in, unless it opened on a command's output.
  const empty = !!list?.data && !shells.length && !choice.job && !restarted
  useEffect(() => { if (empty) void create() }, [empty]) // eslint-disable-line react-hooks/exhaustive-deps
  const remove = async (n: number) => {
    setError('')
    try {
      await request(endpoint + '/' + n, undefined, undefined, 'DELETE')
      setChanged(v => v + 1)
      return true
    } catch (e) { setError(errorText(e)) }
  }
  const close = async (n: number) => {
    if (await remove(n) && shell?.n === n) pick({shell: shells.find(s => s.n !== n)?.n || 0, job: 0})
  }
  const restart = async () => {
    const old = shell
    if (await create() && old?.end) await remove(old.n)
  }
  function press(e: MouseEvent, {url, path, line}: Pressed) {
    if (url) window.open(url, '_blank', 'noopener')
    else if (!outside(e, canReveal)) openFile(path, line)
    else request(conversationEndpoint(conversation) + '/reveal', {path}).catch(e => setError(say('탐색기에서 열 수 없음 · {error}', {error: errorText(e)})))
  }
  const path = job ? conversationEndpoint(conversation) + '/background/' + job.n + '/ws' : shell ? endpoint + '/' + shell.n + '/ws' : ''
  const url = path && run ? path + '?run=' + encodeURIComponent(run) : ''
  const why = shell?.end || (ended.url === url ? ended.why : '')
  useActions({findOutput: !!url && (() => setFinding(true))})
  return <div className="pbody flush terminal-view">
    {(list?.error || error) && <ErrorBand stage={say('터미널')} text={error || list!.error!}/>}
    {restarted && <ErrorBand stage={say('터미널')} text={say('콘솔이 다시 켜져 열려 있던 셸은 끝남 · 탭을 누르거나 새 터미널을 연다')}/>}
    {choice.job > 0 && list?.data && !job && <ErrorBand stage={say('터미널')} text={say('이 백그라운드 명령의 출력이 더는 없음: 세션이 끝났거나 오래된 명령')}/>}
    <div className="ttabs" role="tablist" aria-label={say('터미널 탭')}>
      {shells.map(s => <span key={'s' + s.n} className={'ttab' + (s === shell ? ' sel' : '')}>
        <button role="tab" aria-selected={s === shell} title={s.end ? s.name + ' · ' + s.end : s.name} onClick={() => pick({shell: s.n, job: 0})}>
          {s.busy && <i className="dot s6 run"/>}{s.name}</button>
        <SureButton className="x" name={say('{name} 탭 닫기', {name: s.name})} label={<Icon name="close"/>} sure={s.busy ? say('도는 중 · 닫기') : ''} run={() => void close(s.n)}/></span>)}
      {jobs.map(j => {
        const state = !j.ended_at ? 'run pulse' : j.exit_code || j.stopped ? 'err' : 'ok'
        return <span key={'j' + j.n} className={'ttab ro' + (j === job ? ' sel' : '')}>
          <button role="tab" aria-selected={j === job} title={say('백그라운드 명령 출력 · 읽기 전용 · {command}', {command: j.command})} onClick={() => pick({shell: 0, job: j.n})}>
            <i className={'dot s6 ' + state}/><span className="tn">{j.command}</span></button>
          <JobControls conversation={conversation} job={j} run={live}/></span>
      })}
      <IconButton name="plus" label={say('새 터미널')} onClick={() => void create()}/>
      <IconButton name="search" label={tip(say('터미널에서 찾기'), 'findOutput')} aria-pressed={finding} disabled={!url} onClick={() => setFinding(!finding)}/>
    </div>
    {url ? <Screen key={url} url={url} readOnly={!!job} phone={phone} finding={finding} closeFind={() => setFinding(false)}
      press={press} onEnd={why => setEnded({url, why})}/> : <div className="term"/>}
    {why && <div className="tend"><i className={'dot s6 ' + ((job ? job.exit_code || job.stopped : shell?.exit) ? 'err' : 'ok')}/>{why}
      {!job && <button type="button" className="btn" onClick={() => void restart()}><Icon name="refresh"/>{say('다시 시작')}</button>}</div>}
  </div>
}
