import { useEffect, useState } from 'react'
import type { Project } from './api'
import { leaveOf, leaves, modes, ruleActions, ruleEffects, ruleGroups, ruleMaker, type Leave, type Mode, type Rule } from './conversation'
import { Choices, SettingsDialog } from './SettingsControls'
import { say } from './text'
import { useRead } from './useRead'

interface Check {
  effect: string; /** A conversation that only plans does not do it. */ reading?: boolean; rule?: Rule; reason?: string
  /** The file it comes to, by a link when linked. */ path?: string; linked?: boolean; outside?: boolean
  /** What a command that connects to the host meets. */ command?: string
}
/** Where a person stands when they open this: the project, and what its conversation may do. A plan has a mode under it. */
export interface Standing { repo: string; mode?: Mode | ''; planning?: boolean }

const examples: Record<string, string> = {read: 'src/config.ts', write: 'deploy/prod.yml', web: 'docs.example.com', mcp: 'github/delete_repo', computer: 'kakaotalk.exe'}
const effects: Record<string, [string, string]> = {...ruleEffects, judge: [say('허락 판단 모델이 정함'), 'info']}
const commands: Record<string, string> = {
  allow: say('명령이 연결할 때는 허용'), ask: say('명령이 연결할 때는 묻기'), deny: say('명령이 연결할 때는 거부'),
  judge: say('명령이 연결할 때는 허락 판단 모델이 정함'), free: say('전체 권한에서는 명령의 연결을 막지 않습니다'),
}

function why({reading, rule, reason, effect}: Check) {
  if (reading) return say('계획 모드에서는 읽기만 합니다')
  if (rule) return <>{say('걸린 규칙')} <code>{rule.target}</code> · {ruleGroups[ruleMaker(rule)]}{reason && ' · ' + reason}</>
  return reason || (effect === 'deny' ? say('파일로 읽거나 쓸 수 없는 경로입니다') : say('맞는 규칙이 없어 권한 모드를 따름'))
}

/** Tells what a call would meet, before the assistant makes one. */
export function RuleTest({projects, at, apps, close}: {projects: Project[]; at: Standing; /** Programs can be worked here. */ apps: boolean; close: () => void}) {
  const [action, setAction] = useState('read'), [target, setTarget] = useState(''), [repo, setRepo] = useState(at.repo || projects[0]?.repo || '')
  const given = at.mode || 'default', [leave, setLeave] = useState<Leave>(leaveOf({mode: given, planning: at.planning})), [asked, setAsked] = useState('')
  const typed = target.trim(), plans = leave === 'plan'
  const mode = !plans ? leave : at.planning ? given : 'default'
  useEffect(() => {
    const wait = setTimeout(() => setAsked(typed), 300)
    return () => clearTimeout(wait)
  }, [typed])
  const read = useRead<Check>(typed && asked === typed ? '/api/permissions/check?' + new URLSearchParams({repo, mode, ...plans && {plans: '1'}, action, target: typed}) : '', 0)
  const check = read?.data
  return <SettingsDialog title={say('규칙 시험')} close={close} footer={<button className="s-text" onClick={close}>{say('닫기')}</button>}>
    <div className="s-field">{say('동작#하나')}<Choices label={say('동작#하나')} values={Object.keys(examples).filter(key => apps || key !== 'computer').map(key => [key, ruleActions[key][0]])} value={action} set={setAction}/></div>
    <label className="s-field">{say('대상')}<input className="rule-input" data-autofocus spellCheck={false} autoComplete="off" placeholder={examples[action]} value={target}
      onChange={e => setTarget(e.target.value)} onKeyDown={e => {if (e.key === 'Enter' && !e.nativeEvent.isComposing) setAsked(typed)}}/></label>
    <label className="s-field">{say('프로젝트#하나')}<select className="rule-input priv" value={repo} onChange={e => setRepo(e.target.value)}>
      {!projects.some(p => p.repo === repo) && <option value={repo}>{repo}</option>}{projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}</select></label>
    <div className="s-field">{say('권한 모드')}<Choices label={say('권한 모드')} values={[...Object.entries(modes), ['plan', leaves.plan]]} value={leave} set={key => setLeave(key as Leave)}/></div>
    <div className="rule-verdict" aria-live="polite">{read?.error ? <small role="alert">{read.error}</small> : !check ? <small>{typed ? '' : say('대상을 적으면 여기에 결과가 보입니다')}</small> : <>
      <b><i className={'dot ' + effects[check.effect][1]}/>{effects[check.effect][0]}</b>
      <small>{why(check)}</small>
      {check.path && <small>{check.linked && say('실제로 가리키는 곳') + ' '}<code>{check.path}</code>{check.outside && ' · ' + say('저장소 밖')}</small>}
      {check.command && check.command !== check.effect && <small>{commands[check.command]}</small>}</>}</div>
    <p className="rule-note">{say('셸 명령은 시험할 수 없습니다. 명령이 읽거나 쓸 경로를 넣어 보세요.')}</p>
  </SettingsDialog>
}
