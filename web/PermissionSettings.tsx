import { useRef, useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { errorText, request, type Project } from './api'
import { ruleActions as actions, ruleEffects, ruleMaker, type Rule } from './conversation'
import { Icon, IconButton } from './icons'
import { Choices, SettingsDialog } from './SettingsControls'
import { CheckSetting, InnerPage, OpenRow } from './Setting'
import { innerPath, settingRows } from './settingRows'
import { RuleTest, type Standing } from './RuleTest'
import { useRead } from './useRead'
import './permissions.css'
import { Loading } from './Loading'
import { say } from './text'

type Settings = {rules: Rule[]; invalid?: {entry:number;raw:unknown;reason:string}[]}

function allowedEffects(action: string) {
  return Object.entries(ruleEffects).filter(([effect]) => action === 'mcp' || action === 'computer' ? effect === 'deny' : action !== 'write' || effect !== 'allow')
}

/** Whether the windows of this computer can be worked, and of the link that GNOME and KDE need for that. */
interface Desk { works: boolean; desktop?: string; on: boolean; why?: string }

/** Lets Theora in where the desktop keeps programs from each other's windows. */
function DeskLink({desk, changed}: {desk: Desk; changed: (desk: Desk) => void}) {
  const [busy, setBusy] = useState(false), [error, setError] = useState('')
  async function change(on: boolean) {
    setError('')
    setBusy(true)
    try { changed(await request<Desk>('/api/desk', {on}, undefined, 'PUT')) }
    catch (err) { setError(errorText(err)) }
    finally { setBusy(false) }
  }
  if (!desk.desktop) return desk.why ? <p className="s-note">{say('이 PC의 앱은 쓸 수 없습니다: {why}', {why: desk.why})}</p> : null
  return <section className="s-group"><div className="s-head"><h2>{say('{desktop} 연결', {desktop: desk.desktop})}</h2></div>
    <CheckSetting of="desk" on={desk.on} disabled={busy} change={on => void change(on)}
      note={say('켜면 Theora가 열린 앱의 창을 찍고, 앞으로 꺼내고, 마우스와 키보드를 대신 쓸 수 있습니다. 모델은 앱마다 허락을 받은 뒤에만 씁니다.')}/>
    {desk.desktop === 'GNOME' && !desk.on && <p className="s-note">{say('GNOME 확장 프로그램 ‘Theora’를 설치합니다. 처음에는 로그아웃했다가 다시 로그인해야 합니다. 끄면 지웁니다.')}</p>}
    {desk.on && desk.why && <p className="banner warn" role="status">{desk.why}</p>}
    {error && <p role="alert">{error}</p>}
  </section>
}

/** What a rule about MCP does not reach. */
const onlyModels = () => <p className="s-note">{say('MCP 규칙은 모델이 부르는 도구에만 듣습니다. 화면에서 PR과 Actions 조회도 끄려면 MCP에서 GitHub 서버를 끄세요.')}</p>

function AddRule({projects, apps, close, saved}: {projects: Project[]; /** Programs can be worked here. */ apps: boolean; close: () => void; saved: () => void}) {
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
    <div className="s-field">{say('동작#하나')}<Choices label={say('동작#하나')} values={Object.entries(actions).filter(([key]) => apps || key !== 'computer').map(([key, [name]]) => [key, name])} value={draft.action}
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

export function PermissionSettings({projects, at, inner, go}: {projects: Project[]; at: Standing; inner: string; go: (address: string) => void}) {
  const [revision, setRevision] = useState(0)
  const result = useRead<Settings>('/api/permissions', revision)
  const data = result?.data
  const read = useRead<Desk>('/api/desk', 0), [changed, setChanged] = useState<Desk>()
  const desk = changed || read?.data, apps = desk?.works !== false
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
  const made = (maker: ReturnType<typeof ruleMaker>) => entries.filter(({rule}) => ruleMaker(rule) === maker)
  const table = (rows: typeof entries) => <div className="rule-groups"><table className="rules-table"><tbody>{rows.map(({rule,index}) => <tr key={index}>
    <td className="rule-effect"><span className="rule-mark"><i className={'dot '+ruleEffects[rule.effect][1]}/>{ruleEffects[rule.effect][0]}</span></td>
    <td className="rule-action">{actions[rule.action][0]}</td>
    <td className="rule-target" title={rule.target}><code><bdi dir="ltr">{rule.target}</bdi></code></td>
    <td className="rule-scope" title={rule.project}>{rule.project && <span className="priv">{projects.find(p => p.repo === rule.project)?.name || rule.project.split(/[\\/]/).pop()}</span>}</td>
    <td className="rule-end">{!rule.locked && <IconButton name="trash" className="s-hide" label={say('{target} 규칙 지우기', {target: rule.target})} onClick={() => setRemove({rule,index})}/>}</td>
  </tr>)}</tbody></table>{rows.some(({rule}) => rule.action === 'mcp') && onlyModels()}</div>
  const failures = <>{result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {error && <p className="banner err" role="alert">{error}</p>}</>
  const loading = !data && !result?.error && <Loading label={say('권한을 읽는 중…')}/>
  const asking = <AlertDialog width="26.25rem" isOpen={!!remove} onOpenChange={open => {if (!open) setRemove(null)}}
    title={say('이 규칙을 지울까요?')} description={remove ? [actions[remove.rule.action][0],remove.rule.target,ruleEffects[remove.rule.effect][0]].join(' ') : ''}
    cancelLabel={say('취소')} actionLabel={say('지우기')} isActionLoading={busy} onAction={drop}/>
  if (inner === 'defaultRules' || inner === 'lockedRules') return <InnerPage title={settingRows[inner].name} back={() => go('/settings/permissions')}>
    {failures}{loading || table(made(inner === 'defaultRules' ? 'default' : 'locked'))}{asking}</InnerPage>
  const own = made('user')
  return <>
    {failures}
    <section className="s-group" data-setting="rules" aria-label={settingRows.rules.name}><div className="s-head"><h2>{settingRows.rules.name}</h2><div className="s-end">
      <button type="button" className="btn" data-setting="ruletest" onClick={() => setTesting(true)}>{say('규칙 시험')}</button>
      <button type="button" className="btn" disabled={!data} onClick={() => setAdding(true)}><Icon name="plus"/>{say('규칙 추가')}</button></div></div>
      {loading || (own.length ? table(own) : data && <p className="s-muted">{say('만든 규칙이 없습니다')}</p>)}</section>
    {testing && <RuleTest projects={projects} at={at} apps={apps} close={() => setTesting(false)}/>}
    {data && <>
      {!!data.invalid?.length && <section className="s-group"><div className="s-head"><h2>{say('쓰지 않는 규칙')}</h2></div><ul className="rules-invalid">{data.invalid.map(row =>
        <li key={row.entry}><code>{JSON.stringify(row.raw)}</code> · {row.reason}</li>
      )}</ul></section>}
      <section className="s-group"><div className="s-head"><h2>{say('Theora가 정한 규칙')}</h2></div>
        <OpenRow of="defaultRules" page="defaultRules" note={say('필요 없는 것은 지울 수 있습니다')} end={say('{n}개', {n: made('default').length})} open={() => go(innerPath('defaultRules'))}/>
        <OpenRow of="lockedRules" page="lockedRules" note={say('암호와 Theora 자료를 지킵니다. 바꿀 수 없습니다')} end={say('{n}개', {n: made('locked').length})} open={() => go(innerPath('lockedRules'))}/></section>
      {adding && <AddRule projects={projects} apps={apps} close={() => setAdding(false)} saved={() => {setAdding(false); setRevision(v => v+1)}}/>}
    </>}
    {desk && <DeskLink desk={desk} changed={setChanged}/>}
    {asking}
  </>
}
