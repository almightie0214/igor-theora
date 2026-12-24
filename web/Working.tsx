import { useContext, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { conversationEndpoint, panelPath } from './api'
import { Busy } from './attention'
import type { View } from './conversation'
import { Clock, compact, duration } from './detail'
import { Icon, IconButton } from './icons'
import { colored } from './Output'
import { usePreferences } from './preferences'
import { connectScreen } from './screen'
import { shapes } from './Steps'
import { VisibleClock } from './VisibleClock'
import { hideSecrets } from './Secret'
import { say } from './text'

export function WorkTime({since}: {since: string}) {
  const seconds = Math.max(0, Math.floor((useContext(Clock) - Date.parse(since)) / 1000))
  return <span role="timer">{duration(seconds * 1000)}</span>
}

export function RetryLine({busy, at, try: n, of}: NonNullable<View['retry']>) {
  const s = Math.max(0, Math.ceil((Date.parse(at) - useContext(Clock)) / 1000))
  return <span className="warn">{say('{why} · {s}초 뒤 다시 시도 ({n}/{of})', {why: busy ? say('서버가 바쁨') : say('연결 끊김'), s, n, of})}</span>
}

const shownLines = 400

/** What a command prints as it prints it. It follows the end while the person is there. The terminal shows more of it. */
function LiveOutput({url}: {url: string}) {
  const [text, setText] = useState('')
  const box = useRef<HTMLPreElement>(null), atEnd = useRef(true)
  useEffect(() => {
    let words = new TextDecoder(), all = ''
    const line = connectScreen(url, {data: (bytes, first) => {
      if (first) { words = new TextDecoder(); all = '' }
      all = (all + words.decode(bytes, {stream: true})).split('\n').slice(-shownLines - 1).join('\n')
      setText(all)
    }, end: () => {}})
    return line.close
  }, [url])
  useLayoutEffect(() => { if (atEnd.current) box.current!.scrollTop = box.current!.scrollHeight }, [text])
  return <div className="wkc"><pre className="out" ref={box} tabIndex={0} aria-label={say('실시간 출력')}
    onScroll={({currentTarget: b}) => { atEnd.current = b.scrollHeight - b.clientHeight - b.scrollTop < 30 }}>
    {colored(text.replace(/\n$/, '')).map((line, i) => <span key={i}>{i > 0 && '\n'}{line}</span>)}</pre></div>
}

/** What the turn is at: how long and how many tokens it took so far, and under it the command, the tool or the wait of this moment. */
export function Working({view, last, navigate}: {view: View; last: string; /** Opens the panel of the conversation, if it has one. */ navigate?: (path: string) => void}) {
  // Stays open for the next command of the turn.
  const [open, setOpen] = useState(false)
  const {command, retry, thinking} = view, {think} = usePreferences()
  const phase = view.sandbox_pending ? say('샌드박스 준비 중') : view.status === 'preparing' ? say('준비 중') : view.status === 'rewinding' ? say('되감는 중') : view.compacting ? say('컨텍스트 압축 중') : thinking ? say('생각 중') : say('작업 중')
  return <div className="working"><Busy/><div><VisibleClock active>
    <span className="working-time"><span role="status">{phase}</span>{view.working_since && <> · <WorkTime since={view.working_since}/></>}{!!view.tokens && ' · ' + say('토큰 {n}', {n: compact(view.tokens)})}</span>
    {retry ? <div className="now"><Icon name="refresh"/><RetryLine {...retry}/></div>
      : command && !view.sandbox_pending ? <>
        <div className="nowcmd"><button type="button" className="now" aria-expanded={open} disabled={!command.n} title={command.line} onClick={() => setOpen(!open)}><Icon name="term"/><code>{command.line}</code></button>
          {navigate && open && !!command.n && <IconButton name="max" label={say('터미널에서 보기')} onClick={() => navigate(panelPath(view.id, 'terminal', {job: command.n!, run: view.run}))}/>}</div>
        {open && command.n ? <LiveOutput key={command.n} url={conversationEndpoint(view.id) + '/background/' + command.n + '/ws?run=' + encodeURIComponent(view.run)}/>
          : last && <code className="last" dir="auto">{hideSecrets(last)}</code>}</>
      : view.activity && !view.sandbox_pending ? <div className="now"><Icon name={shapes[view.kind || 'other']}/><span>{view.activity}</span></div>
      : thinking?.title && think !== 'hide' && <div className="now"><Icon name="think"/><span>{thinking.title}</span></div>}
  </VisibleClock></div></div>
}
