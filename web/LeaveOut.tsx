import { useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import { Icon } from './icons'
import type { Row } from './McpSettings'
import { readingOf, type Guides } from './memory'
import type { SkillList } from './SkillSettings'
import { say } from './text'
import { leftOutName } from './transcript'
import { useRead } from './useRead'

const nameOf = (key: string) => key.startsWith('mcp:') ? key.slice(4) : leftOutName(key)
const letters = (n?: number) => n === undefined ? '' : n ? say('{n}자', {n: n.toLocaleString()}) : say('비어 있음')

/** What a new conversation starts with but for the instructions of the project, each to be kept out until the first words go. */
export function LeaveOut({repo, left, set}: {repo: string; left: string[]; set: (left: string[]) => void}) {
  const [open, setOpen] = useState(false), label = say('이 대화에 넣을 것')
  const said = left.length > 1 ? say('{n}개 뺌', {n: left.length}) : left.length ? say('{name} 뺌', {name: nameOf(left[0])}) : ''
  return <Popover label={label} placement="below" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} content={open && <Choices repo={repo} title={label} left={left} set={set}/>}>
    {trigger => <button type="button" className="ctx leave-out" aria-label={[label, said].filter(Boolean).join(': ')} title={label} {...trigger}><Icon name="context"/>{said && <span>{said}</span>}</button>}
  </Popover>
}

function Choices({repo, title, left, set}: {repo: string; title: string; left: string[]; set: (left: string[]) => void}) {
  const memory = useRead<Guides>(readingOf(repo), 0), skills = useRead<SkillList>('/api/skills', 0), mcp = useRead<{servers: Row[]}>('/api/mcp', 0)
  const kept = memory?.data?.guides.filter(g => (g.name === 'user' || g.name === 'project') && !g.barred)
  const rows: [key: string, size: string][] = [['memory', letters(kept?.reduce((n, g) => n + g.text.length, 0))], ['skills', letters(skills?.data?.size)],
    ...(mcp?.data?.servers ?? []).filter(s => s.on && s.state !== 'err').map((s): [string, string] => ['mcp:' + s.name, s.size ? say('도구 {n}개', {n: s.offers?.length ?? 0}) + ' · ' + letters(s.size) : ''])]
  const error = memory?.error || skills?.error || mcp?.error
  return <div className="put-in"><h3>{title}</h3>
    {rows.map(([key, size]) => <label key={key}><input type="checkbox" checked={!left.includes(key)} onChange={e => set(e.target.checked ? left.filter(k => k !== key) : [...left, key])}/>
      <span className="ell">{nameOf(key)}</span><small>{size}</small></label>)}
    {error && <div role="alert">{error}</div>}
    <p>{say('첫 말을 보내면 바꿀 수 없습니다. AGENTS.md는 늘 들어갑니다.')}</p></div>
}
