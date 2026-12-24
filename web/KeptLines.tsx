import { useState } from 'react'
import { request } from './api'
import type { ToolCall } from './conversation'
import { Icon } from './icons'
import { guidePath } from './memory'
import { skillPath, type SkillList } from './SkillSettings'
import { say } from './text'
import { toastFailure } from './Toast'
import { useRead } from './useRead'

function KeptSkill({name, added, go}: {name: string; added: string; go: (address: string) => void}) {
  const [version, setVersion] = useState(0), skill = useRead<SkillList>('/api/skills', version)?.data?.skills.find(s => s.name === name)
  return <div className="flow"><Icon name="puzzle"/><span>{say('스킬에 적음')}</span><code>{name}</code><span className="plus">{added}</span>
    {skill && (skill.on ? <button type="button" className="btn" onClick={() => go(skillPath(name))}>{say('보기')}</button>
      : <button type="button" className="btn" onClick={() => request('/api/skills/' + encodeURIComponent(name), {on: true}, undefined, 'PUT').catch(toastFailure).finally(() => setVersion(n => n + 1))}>{say('켜기')}</button>)}</div>
}

/** What a turn wrote that later conversations take in: the memories and skills. */
export function KeptLines({calls, go}: {calls: ToolCall[]; go: (address: string) => void}) {
  const kept = new Map<string, number>()
  for (const {kept: what, change} of calls) if (what) kept.set(what, (kept.get(what) ?? 0) + (change?.added ?? 0))
  return [...kept].map(([what, n]) => {
    const added = n ? say('+{n}줄', {n}) : ''
    return what.startsWith('skill/') ? <KeptSkill key={what} name={what.slice(6)} added={added} go={go}/>
      : <div className="flow" key={what}><Icon name="book"/><span>{what === 'user' ? say('사용자 기억에 적음') : say('프로젝트 기억에 적음')}</span><span className="plus">{added}</span>
        <button type="button" className="btn" onClick={() => go(guidePath(what))}>{say('보기')}</button></div>
  })
}
