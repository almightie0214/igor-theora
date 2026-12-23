import { useState, type ReactNode } from 'react'
import { Icon } from './icons'
import { withSecrets } from './Secret'
import { say } from './text'

const first = 5, last = 12, whole = 24

const escapes = /\x1b(?:\[([0-?]*)[ -/]*([@-~])|\][^\x07\x1b]*(?:\x07|\x1b\\|$)|[@-Z\\-_])/g
const colors: Record<string, string> = {1: 'err', 2: 'ok', 3: 'warn', 4: 'info', 5: 'info', 6: 'info'}

/** A command's lines with the colours it printed. What a terminal would write over is left out. */
export function colored(text: string): ReactNode[][] {
  let bold = false, dim = false, color = ''
  return text.split('\n').map(line => {
    const at = line.replace(/\r$/, '').lastIndexOf('\r'), out: ReactNode[] = []
    const put = (words: string) => {
      if (!words) return
      const look = [bold && 'bold', dim && 'faint', color].filter(Boolean).join(' ')
      out.push(look ? <span className={look} key={out.length}>{withSecrets(words)}</span> : withSecrets(words))
    }
    let from = at + 1
    for (const m of line.matchAll(escapes)) {
      if (m.index >= from) { put(line.slice(from, m.index)); from = m.index + m[0].length }
      if (m[2] !== 'm') continue
      const codes = (m[1] || '0').split(';').map(Number)
      for (let i = 0; i < codes.length; i++) {
        const c = codes[i]
        if (c === 0) { bold = dim = false; color = '' }
        else if (c === 1) bold = true
        else if (c === 2) dim = true
        else if (c === 22) bold = dim = false
        else if (c === 39) color = ''
        else if (c === 38 || c === 48) i += codes[i + 1] === 5 ? 2 : 4
        else if (c >= 30 && c < 38 || c >= 90 && c < 98) color = colors[c % 10] ?? ''
      }
    }
    put(line.slice(from).replace(/\r$/, ''))
    return out
  })
}

/** Lines with their number in front, as reading a part of a file gives them. */
const numbered = (text: string): ReactNode[][] => text.split('\n').map(line => {
  const m = /^(\d+):(.*)$/.exec(line)
  return m ? [<span className="n" key="n">{m[1]}</span>, withSecrets(m[2])] : [withSecrets(line)]
})

const joined = (lines: ReactNode[][]) => lines.map((line, i) => <span key={i}>{i > 0 && '\n'}{line}</span>)

/** What a call gave back. A long one shows its first and last lines, and how many are between. */
export function Output({text, numbers}: {text: string; numbers?: boolean}) {
  const [open, setOpen] = useState(false)
  if (!text.trim()) return <div className="none">{say('출력 없음')}</div>
  const lines = (numbers ? numbered : colored)(text.replace(/\n+$/, ''))
  if (lines.length <= whole) return <pre className="out" tabIndex={0}>{joined(lines)}</pre>
  const n = (lines.length - first - last).toLocaleString()
  const more = <button type="button" className="hid" aria-expanded={open} onClick={() => setOpen(!open)}>
    <Icon name={open ? 'fold' : 'more'}/>{open ? say('{n}줄 숨기기', {n}) : say('숨은 {n}줄 보기', {n})}</button>
  return open ? <><pre className="out" tabIndex={0}>{joined(lines)}</pre>{more}</>
    : <><pre className="out first">{joined(lines.slice(0, first))}</pre>{more}<pre className="out" tabIndex={0}>{joined(lines.slice(-last))}</pre></>
}
