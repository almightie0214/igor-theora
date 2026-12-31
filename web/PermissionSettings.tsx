import { useRef, useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { errorText, request, type Project } from './api'
import { ruleActions as actions, ruleEffects, ruleGroups as groups, ruleMaker, type Rule } from './conversation'
import { Icon, IconButton } from './icons'
import { Choices, SettingsDialog } from './SettingsControls'
import { RuleTest, type Standing } from './RuleTest'
import { useRead } from './useRead'
import './permissions.css'
import { Loading } from './Loading'
import { say } from './text'

type Settings = {rules: Rule[]; invalid?: {entry:number;raw:unknown;reason:string}[]}

function allowedEffects(action: string) {
  return Object.entries(ruleEffects).filter(([effect]) => action === 'mcp' || action === 'computer' ? effect === 'deny' : action !== 'write' || effect !== 'allow')
}

/** What a rule about MCP does not reach. */
const onlyModels = () => <p className="s-note">{say('MCP 규칙은 모델이 부르는 도구에만 듣습니다. 화면에 보이는 PR도 끄려면 MCP에서 GitHub 서버를 끄세요.')}</p>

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
    <div className="s-field">{say('동작#하나')}<Choices label={say('동작#하나')} values={Object.entries(actions).map(([key, [name]]) => [key, name])} value={draft.action}
      set={action => setDraft(d => ({...d, action, effect:allowedEffects(action).some(([key]) => key === d.effect) ? d.effect : allowedEffects(action)[0][0]}))}/></div>
    <label className="s-field">{say('대상')}<input className="rule-input" data-autofocus placeholder={actions[draft.action][1]} required value={draft.target}
      onChange={e => {const target = e.target.value; setDraft(d => ({...d, target}))}} onKeyDown={e => {if (e.key === 'Enter' && draft.target.trim()) void save()}}/></label>
    <div className="s-field">{say('결과')}<Choices label={say('결과')} values={choices.map(([key, [name]]) => [key, name])} value={draft.effect} set={effect => setDraft(d => ({...d, effect}))}/></div>
    <label className="s-field">{say('범위')}<select className={draft.project ? 'rule-input priv' : 'rule-input'} value={draft.project} onChange={e => {const project = e.target.value; setDraft(d => ({...d, project}))}}>
      <option value="">{say('모든 프로젝트')}</option>{projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
    </select></label>
    {draft.action === 'mcp' && onlyModels()}
    {error && <p role="alert">{error}</p>}
  </SettingsDialog>
}

export function PermissionSettings({projects, at}: {projects: Project[]; at: Standing}) {
  const [revision, setRevision] = useState(0)
  const result = useRead<Settings>('/api/permissions', revision)
  const data = result?.data
  const [adding, setAdding] = useState(false), [testing, setTesting] = useState(false)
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
      <button className="s-text" data-setting="ruletest" onClick={() => setTesting(true)}><Icon name="check"/>{say('규칙 시험')}</button>
      <button className="s-text" disabled={!data} onClick={() => setAdding(true)}><Icon name="plus"/>{say('규칙 추가')}</button></div></div>
    {testing && <RuleTest projects={projects} at={at} close={() => setTesting(false)}/>}
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {error && <p className="banner err" role="alert">{error}</p>}
    {!data ? !result?.error && <Loading label={say('권한을 읽는 중…')}/> : <>
      <div className="rule-groups">{Object.entries(groups).map(([key, group]) => {
        const rows = entries.filter(({rule}) => ruleMaker(rule) === key)
        if (!rows.length) return null
        return <section className="s-group" key={key} aria-label={say('{group} 규칙', {group})}><div className="s-head"><h2>{key === 'locked' && <Icon name="lock"/>}{group}</h2><small>{rows.length}</small></div>
          <table className="rules-table"><tbody>{rows.map(({rule,index}) => <tr key={index}>
            <td className="rule-effect"><span className="rule-mark"><i className={'dot '+ruleEffects[rule.effect][1]}/>{ruleEffects[rule.effect][0]}</span></td>
            <td className="rule-action">{actions[rule.action][0]}</td>
            <td className="rule-target" title={rule.target}><code><bdi dir="ltr">{rule.target}</bdi></code></td>
            <td className="rule-scope" title={rule.project}>{rule.project && <span className="priv">{projects.find(p => p.repo === rule.project)?.name || rule.project.split(/[\\/]/).pop()}</span>}</td>
            <td className="rule-end">{!rule.locked && <IconButton name="trash" className="s-hide" label={say('{target} 규칙 지우기', {target: rule.target})} onClick={() => setRemove({rule,index})}/>}</td>
          </tr>)}</tbody></table>{rows.some(({rule}) => rule.action === 'mcp') && onlyModels()}</section>
      })}</div>
      {!!data.invalid?.length && <section className="s-group"><div className="s-head"><h2>{say('쓰지 않는 규칙')}</h2></div><ul className="rules-invalid">{data.invalid.map(row =>
        <li key={row.entry}><code>{JSON.stringify(row.raw)}</code> · {row.reason}</li>
      )}</ul></section>}
      {adding && <AddRule projects={projects} close={() => setAdding(false)} saved={() => {setAdding(false); setRevision(v => v+1)}}/>}
      <AlertDialog width={420} isOpen={!!remove} onOpenChange={open => {if (!open) setRemove(null)}}
        title={say('이 규칙을 지울까요?')} description={remove ? [actions[remove.rule.action][0],remove.rule.target,ruleEffects[remove.rule.effect][0]].join(' ') : ''}
        cancelLabel={say('취소')} actionLabel={say('지우기')} isActionLoading={busy} onAction={drop}/>
    </>}
  </>
}
