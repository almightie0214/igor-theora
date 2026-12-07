import { createElement, Fragment, type ReactNode } from 'react'

function inline(text: string): ReactNode[] {
  const tokens = /(`[^`\n]+`|\[[^\]\n]+\]\([^\s)]+\)|\*\*[^*\n]+\*\*|__[^_\n]+__|\*[^*\n]+\*|_[^_\n]+_)/g
  return text.split(tokens).map((part, i) => {
    if (i % 2 === 0) return part
    if (part.startsWith('`')) return <code key={i}>{part.slice(1,-1)}</code>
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
const list = /^\s*(-|\*|\+|\d+\.)\s+(.+)$/
export function Markdown({text}: {text: string}) {
  const lines = text.replace(/\r\n?/g,'\n').split('\n')
  const blocks: ReactNode[] = []
  const table = (i: number) => lines[i]?.includes('|') && lines[i+1]?.includes('|') && cells(lines[i+1]).every(s => /^:?-{3,}:?$/.test(s))
  const heading = /^(#{1,6})\s+(.+)$/
  for (let i = 0; i < lines.length;) {
    const start = i, line = lines[i++]
    if (!line.trim()) continue
    if (/^\s*```/.test(line)) {
      const code = []
      while (i < lines.length && !/^\s*```\s*$/.test(lines[i])) code.push(lines[i++])
      i++
      blocks.push(<pre key={start}><code>{code.join('\n')}</code></pre>)
    } else if (heading.test(line)) {
      const [, hashes, title] = heading.exec(line)!
      blocks.push(createElement('h' + hashes.length, {key:start}, inline(title)))
    } else if (table(start)) {
      i++
      const rows = []
      while (lines[i]?.includes('|')) rows.push(cells(lines[i++]))
      blocks.push(<div key={start} className="md-table"><table><thead><tr>{cells(line).map((v,j) => <th key={j}>{inline(v)}</th>)}</tr></thead>
        <tbody>{rows.map((row,k) => <tr key={k}>{row.map((v,j) => <td key={j}>{inline(v)}</td>)}</tr>)}</tbody></table></div>)
    } else if (list.test(line)) {
      const ordered = /^\s*\d/.test(line)
      const items = [line]
      while (list.test(lines[i] || '') && /^\s*\d/.test(lines[i]) === ordered) items.push(lines[i++])
      const Tag = ordered ? 'ol' : 'ul'
      blocks.push(<Tag key={start}>{items.map((s,j) => <li key={j}>{inline(list.exec(s)![2])}</li>)}</Tag>)
    } else {
      const paragraph = [line]
      while (lines[i]?.trim() && !/^\s*```/.test(lines[i]) && !heading.test(lines[i]) && !list.test(lines[i]) && !table(i)) paragraph.push(lines[i++])
      blocks.push(<p key={start}>{paragraph.map((s,j) => <Fragment key={j}>{j > 0 && <br/>}{inline(s)}</Fragment>)}</p>)
    }
  }
  return <div className="markdown">{blocks}</div>
}
