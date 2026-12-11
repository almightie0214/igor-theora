import { createContext, createElement, Fragment, useContext, type ReactNode } from 'react'

/** Opens a file the text names in the panel; absent where there is no conversation to read it through. */
export const OpenFile = createContext<((path: string, line?: number) => void) | undefined>(undefined)
// A path with a folder (web/Panel.tsx, C:\x\y.go, /tmp/a.txt), or a bare file name followed by its line (main.go:12).
const pathPattern = String.raw`((?:[A-Za-z]:[\\/]|/)?(?:[\w.-]+[\\/])+[\w.-]*\w\.[A-Za-z0-9]+|[\w.-]*\w\.[A-Za-z0-9]+(?=:\d))(?::(\d+))?`
const paths = new RegExp(String.raw`(?<![\w./\\:-])` + pathPattern + String.raw`(?![\w/\\])`, 'g')
const wholePath = new RegExp('^' + pathPattern + '$')

export function FileLink({path, line}: {path: string; line?: number}) {
  const open = useContext(OpenFile)
  const label = path + (line ? ':' + line : '')
  return open ? <button className="flink" title="패널에서 보기" onClick={() => open(path, line)}>{label}</button> : <code>{label}</code>
}
function Paths({text}: {text: string}) {
  const open = useContext(OpenFile)
  if (!open) return text
  const out: ReactNode[] = []
  let last = 0
  for (const m of text.matchAll(paths)) {
    out.push(text.slice(last, m.index), <FileLink key={m.index} path={m[1]} line={Number(m[2]) || undefined}/>)
    last = m.index + m[0].length
  }
  return <>{out}{text.slice(last)}</>
}
function Code({text}: {text: string}) {
  const m = wholePath.exec(text)
  return m ? <FileLink path={m[1]} line={Number(m[2]) || undefined}/> : <code>{text}</code>
}

function inline(text: string): ReactNode[] {
  const tokens = /(`[^`\n]+`|\[[^\]\n]+\]\([^\s)]+\)|\*\*[^*\n]+\*\*|__[^_\n]+__|\*[^*\n]+\*|_[^_\n]+_)/g
  return text.split(tokens).map((part, i) => {
    if (i % 2 === 0) return <Paths key={i} text={part}/>
    if (part.startsWith('`')) return <Code key={i} text={part.slice(1,-1)}/>
    if (part.startsWith('[')) {
      const split = part.indexOf('](')
      const label = part.slice(1,split), href = part.slice(split + 2,-1)
      try {
        const url = new URL(href)
        if (['https:', 'http:'].includes(url.protocol)) return <a key={i} href={url.href} target="_blank" rel="noopener noreferrer">{label}</a>
      } catch { /* Keep the link label as plain text. */ }
      return label
    }
    return part[0] === part[1] ? <strong key={i}>{part.slice(2,-2)}</strong> : <em key={i}>{part.slice(1,-1)}</em>
  })
}
const cells = (line: string) => line.trim().replace(/^\||\|$/g,'').split('|').map(s => s.trim())
const list = /^(\s*)([-*+]|\d+\.)\s+/
function measurePrefix(text: string, limit = Infinity) {
  let width = 0, length = 0
  while (length < text.length && width < limit) {
    width += text[length++] === '\t' ? 4 - width % 4 : 1
  }
  return {width, length}
}
function blocks(lines: string[]): ReactNode[] {
  const result: ReactNode[] = []
  const table = (i: number) => lines[i]?.includes('|') && lines[i+1]?.includes('|') && cells(lines[i+1]).every(s => /^:?-{3,}:?$/.test(s))
  const heading = /^(#{1,6})\s+(.+)$/
  for (let i = 0; i < lines.length;) {
    const start = i, line = lines[i++]
    if (!line.trim()) continue
    if (/^\s*```/.test(line)) {
      const code = []
      while (i < lines.length && !/^\s*```\s*$/.test(lines[i])) code.push(lines[i++])
      i++
      result.push(<pre key={start}><code>{code.join('\n')}</code></pre>)
    } else if (heading.test(line)) {
      const [, hashes, title] = heading.exec(line)!
      result.push(createElement('h' + hashes.length, {key:start}, inline(title)))
    } else if (table(start)) {
      i++
      const rows = []
      while (lines[i]?.includes('|')) rows.push(cells(lines[i++]))
      result.push(<div key={start} className="md-table"><table><thead><tr>{cells(line).map((v,j) => <th key={j}>{inline(v)}</th>)}</tr></thead>
        <tbody>{rows.map((row,k) => <tr key={k}>{row.map((v,j) => <td key={j}>{inline(v)}</td>)}</tr>)}</tbody></table></div>)
    } else if (list.test(line)) {
      let item = list.exec(line)!
      const base = measurePrefix(item[1]).width, first = parseInt(item[2], 10)
      const ordered = !Number.isNaN(first)
      const items: ReactNode[] = []
      for (;;) {
        const body = [item.input.slice(item[0].length)]
        const markerEnd = base + item[2].length
        const contentStart = measurePrefix(item[0]).width
        while (i < lines.length) {
          const next = lines[i], indent = /^\s*/.exec(next)![0]
          const {width, length} = measurePrefix(indent, contentStart)
          if (indent.length < next.length && width <= markerEnd) break
          body.push(' '.repeat(Math.max(0, width - contentStart)) + next.slice(length))
          i++
        }
        items.push(<li key={items.length}>{blocks(body)}</li>)
        const sibling = list.exec(lines[i] || '')
        if (!sibling || measurePrefix(sibling[1]).width !== base || /^\d/.test(sibling[2]) !== ordered) break
        item = sibling
        i++
      }
      result.push(ordered ? <ol key={start} start={first === 1 ? undefined : first}>{items}</ol> : <ul key={start}>{items}</ul>)
    } else {
      const paragraph = [line]
      while (lines[i]?.trim() && !/^\s*```/.test(lines[i]) && !heading.test(lines[i]) && !list.test(lines[i]) && !table(i)) paragraph.push(lines[i++])
      result.push(<p key={start}>{paragraph.map((s,j) => <Fragment key={j}>{j > 0 && <br/>}{inline(s)}</Fragment>)}</p>)
    }
  }
  return result
}
export function Markdown({text}: {text: string}) {
  return <div className="markdown">{blocks(text.replace(/\r\n?/g,'\n').split('\n'))}</div>
}
