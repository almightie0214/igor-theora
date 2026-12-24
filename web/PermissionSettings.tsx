import { useRef, useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { errorText, request, type Project } from './api'
import { ruleActions as actions, type Rule } from './conversation'
import { Icon, IconButton } from './icons'
import { SettingsDialog } from './SettingsControls'
import { useRead } from './useRead'
import './permissions.css'
import { Loading } from './Loading'
import { say } from './text'

const effects: Record<string, [string, string]> = {allow: [say('허용'), 'ok'], ask: [say('묻기'), 'warn'], deny: [say('거부'), 'err']}
const groups = {user: say('사용자'), default: say('기본#규칙'), locked: say('잠금')}
const groupOf = (r: Rule) => r.locked ? 'locked' : r.default ? 'default' : 'user'
type Settings = {rules: Rule[]; invalid?: {entry:number;raw:unknown;reason:string}[]}

function allowedEffects(action: string) {
  return Object.entries(effects).filter(([effect]) => action === 'mcp' ? effect === 'deny' : action !== 'write' || effect !== 'allow')
}

function Choices({label, values, value, set}: {label: string; values: [string, string][]; value: string; set: (v: string) => void}) {
  return <div className="s-seg" role="group" aria-label={label}>{values.map(([key, name]) =>
    <button type="button" key={key} aria-pressed={value === key} onClick={() => set(key)}>{name}</button>)}</div>
}

function AddRule({projects, close, saved}: {projects: Project[]; close: () => void; saved: () => void}) {
  const [draft, setDraft] = useState({action:'read', target:'', effect:'ask', project:''})
  const [busy, setBusy] = useState(false)
  const saving = useRef(false)
  const [error, setError] = useState('')
  async function save() {
    // A second Enter before the first save answers would add the rule twice.
    if (saving.current) return
    saving.current = true
    setBusy(true)
    setError('')
    try {
      await request('/api/permissions', {...draft, target:draft.target.trim()})
      saved()
    } catch (err) { setError(errorText(err)) }
    finally { saving.current = false; setBusy(false) }
  }
  const choices = allowedEffects(draft.action)
  return <SettingsDialog title={say('규칙 추가')} close={() => {if (!busy) close()}} footer={<>
    <button className="s-text" onClick={close} disabled={busy}>{say('취소')}</button>
    <button className="s-text primary" onClick={save} disabled={busy || !draft.target.trim()}>{say('추가')}</button></>}>
    <div className="s-field">{say('동작')}<Choices label={say('동작')} values={Object.entries(actions).map(([key, [name]]) => [key, name])} value={draft.action}
      set={action => setDraft(d => ({...d, action, effect:allowedEffects(action).some(([key]) => key === d.effect) ? d.effect : allowedEffects(action)[0][0]}))}/></div>
    <label className="s-field">{say('대상')}<input className="rule-input" data-autofocus placeholder={actions[draft.action][1]} required value={draft.target}
      onChange={e => {const target = e.target.value; setDraft(d => ({...d, target}))}} onKeyDown={e => {if (e.key === 'Enter' && draft.target.trim()) void save()}}/></label>
    <div className="s-field">{say('결과')}<Choices label={say('결과')} values={choices.map(([key, [name]]) => [key, name])} value={draft.effect} set={effect => setDraft(d => ({...d, effect}))}/></div>
    <label className="s-field">{say('범위')}<select className="rule-input" value={draft.project} onChange={e => {const project = e.target.value; setDraft(d => ({...d, project}))}}>
      <option value="">{say('모든 프로젝트')}</option>{projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
    </select></label>
    {error && <p role="alert">{error}</p>}
  </SettingsDialog>
}

export function PermissionSettings({projects}: {projects: Project[]}) {
  const [revision, setRevision] = useState(0)
  const result = useRead<Settings>('/api/permissions', revision)
  const data = result?.data
  const [adding, setAdding] = useState(false)
  const [remove, setRemove] = useState<{rule: Rule; index: number} | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function drop() {
    if (!remove) return
    setError('')
    setBusy(true)
    try { await request('/api/permissions/'+remove.index, remove.rule, undefined, 'DELETE') }
    catch (err) { setError(errorText(err)) }
    finally { setBusy(false); setRemove(null); setRevision(v => v+1) }
  }
  const entries = data?.rules.map((rule,index) => ({rule,index})) || []
  return <>
    <div className="s-head" data-setting="rules"><div className="s-end">
      <button className="s-text" disabled={!data} onClick={() => setAdding(true)}><Icon name="plus"/>{say('규칙 추가')}</button></div></div>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {error && <p className="banner err" role="alert">{error}</p>}
    {!data ? !result?.error && <Loading label={say('권한을 읽는 중…')}/> : <>
      {Object.entries(groups).map(([key, group]) => {
        const rows = entries.filter(({rule}) => groupOf(rule) === key)
        if (!rows.length) return null
        return <section className="s-group" key={key} aria-label={say('{group} 규칙', {group})}><div className="s-head"><h2>{key === 'locked' && <Icon name="lock"/>}{group}</h2><small>{rows.length}</small></div>
          <table className="rules-table"><tbody>{rows.map(({rule,index}) => <tr key={index}>
            <td className="rule-effect"><span className="rule-mark"><i className={'dot '+effects[rule.effect][1]}/>{effects[rule.effect][0]}</span></td>
            <td className="rule-action">{actions[rule.action][0]}</td>
            <td className="rule-target" title={rule.target}><code><bdi dir="ltr">{rule.target}</bdi></code></td>
            <td className="rule-scope" title={rule.project}>{rule.project && (projects.find(p => p.repo === rule.project)?.name || rule.project.split(/[\\/]/).pop())}</td>
            <td className="rule-end">{!rule.locked && <IconButton name="trash" className="s-hide" label={say('{target} 규칙 지우기', {target: rule.target})} onClick={() => setRemove({rule,index})}/>}</td>
          </tr>)}</tbody></table></section>
      })}
      {!!data.invalid?.length && <section className="s-group"><div className="s-head"><h2>{say('쓰지 않는 규칙')}</h2></div><ul className="rules-invalid">{data.invalid.map(row =>
        <li key={row.entry}><code>{JSON.stringify(row.raw)}</code> · {row.reason}</li>
      )}</ul></section>}
      {adding && <AddRule projects={projects} close={() => setAdding(false)} saved={() => {setAdding(false); setRevision(v => v+1)}}/>}
      <AlertDialog width={420} isOpen={!!remove} onOpenChange={open => {if (!open) setRemove(null)}}
        title={say('이 규칙을 지울까요?')} description={remove ? [actions[remove.rule.action][0],remove.rule.target,effects[remove.rule.effect][0]].join(' ') : ''}
        cancelLabel={say('취소')} actionLabel={say('지우기')} isActionLoading={busy} onAction={drop}/>
    </>}
  </>
}
