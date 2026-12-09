import { useState, type FormEvent } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { errorText, request, type Project } from './api'
import { modes, type Mode, type Rule } from './conversation'
import { IconButton } from './icons'
import { useRead } from './useRead'
import './permissions.css'

const actions: Record<string, [string, string]> = {
  read: ['파일 읽기', '경로 예 · I:\\project\\x\\**'],
  write: ['파일 쓰기', '경로 예 · I:\\project\\x\\**'],
  web: ['웹', '도메인 예 · github.com'],
  mcp: ['MCP', '서버/도구 예 · github/search'],
  theora: ['Theora', 'Theora 도구 이름 예 · task_status'],
}
const effects: Record<string, [string, string]> = {allow: ['허용', 'ok'], deny: ['거부', 'err'], ask: ['묻기', 'warn']}
const groups = ['잠금', '사용자', '기본']
const groupOf = (r: Rule) => r.locked ? '잠금' : r.default ? '기본' : '사용자'
type Settings = {mode: Mode; rules: Rule[]; invalid?: {entry:number;raw:unknown;reason:string}[]}

function allowedEffects(action: string) {
  return Object.entries(effects).filter(([effect]) => action === 'mcp' ? effect === 'deny' : action !== 'write' || effect !== 'allow')
}

export function PermissionSettings({projects}: {projects: Project[]}) {
  const [revision, setRevision] = useState(0)
  const result = useRead<Settings>('/api/permissions', revision)
  const data = result?.data
  const [draft, setDraft] = useState({action:'read', target:'', effect:'ask', project:''})
  const [remove, setRemove] = useState<{rule: Rule; index: number} | null>(null)
  const [error, setError] = useState({method:'', message:''})
  const [busy, setBusy] = useState(false)
  async function save(path: string, body: unknown, method: string) {
    setError({method:'', message:''})
    setBusy(true)
    try {
      await request(path, body, undefined, method)
      if (method === 'POST') setDraft({...draft, target:''})
    } catch (err) {
      setError({method, message:errorText(err)})
    } finally {
      setBusy(false)
      setRemove(null)
      setRevision(v => v+1)
    }
  }
  function add(event: FormEvent) {
    event.preventDefault()
    void save('/api/permissions', {...draft, target:draft.target.trim()}, 'POST')
  }
  const entries = data?.rules.map((rule,index) => ({rule,index})) || []
  return <div className="col rules-page">
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {!data ? !result?.error && <p role="status">권한을 읽는 중…</p> : <>
      <label className="mode-choice">새 대화의 권한 모드
        <select value={data.mode} disabled={busy} onChange={e => save('/api/conversations/mode', {mode:e.target.value}, 'PUT')}>
          {Object.entries(modes).map(([value,label]) => <option key={value} value={value}>{label}</option>)}
        </select>
      </label>
      {error.method === 'PUT' && <p className="banner err" role="alert">{error.message}</p>}
      <h2>권한 규칙</h2>
      <table className="rules-table" aria-label="권한 규칙"><colgroup><col className="c-action"/><col/><col className="c-effect"/><col className="c-scope"/><col className="c-end"/></colgroup>
      {groups.map(group => {
        const rows = entries.filter(({rule}) => groupOf(rule) === group)
        if (!rows.length) return null
        return <tbody key={group}><tr className="group-heading"><th colSpan={5} scope="rowgroup">{group}</th></tr>
          {rows.map(({rule,index}) => <tr className="rule-row" key={index}>
            <td>{actions[rule.action][0]}</td><td className="rule-target" title={rule.target}><code><bdi dir="ltr">{rule.target}</bdi></code></td>
            <td><span className="rule-mark"><i className={'dot '+effects[rule.effect][1]}/>{effects[rule.effect][0]}</span></td>
            <td title={rule.project}>{rule.project ? projects.find(p => p.repo === rule.project)?.name || rule.project.split(/[\\/]/).pop() : '모든 프로젝트'}</td>
            <td>{!rule.locked && <IconButton name="trash" label={rule.target+' 규칙 지우기'} onClick={() => setRemove({rule,index})}/>}</td>
          </tr>)}</tbody>
      })}</table>
      {error.method === 'DELETE' && <p className="banner err" role="alert">{error.message}</p>}
      {!!data.invalid?.length && <section><h2>쓰지 않는 규칙</h2><ul>{data.invalid.map(row =>
        <li key={row.entry}><code>{JSON.stringify(row.raw)}</code> · {row.reason}</li>
      )}</ul></section>}
      <h2>규칙 더하기</h2>
      <form onSubmit={add}><fieldset disabled={busy}>
        <label><select aria-label="동작" value={draft.action} onChange={e => {
          const action = e.target.value
          const choices = allowedEffects(action)
          setDraft({...draft, action, effect:choices.some(([key]) => key === draft.effect) ? draft.effect : choices[0][0]})
        }}>
          {Object.entries(actions).map(([value,[label]]) => <option key={value} value={value}>{label}</option>)}
        </select></label>
        <label><input aria-label="대상" placeholder={actions[draft.action][1]} title={actions[draft.action][1]} required value={draft.target} onChange={e => setDraft({...draft, target:e.target.value})}/></label>
        <label><select aria-label="결과" value={draft.effect} onChange={e => setDraft({...draft, effect:e.target.value})}>
          {allowedEffects(draft.action).map(([value,[label]]) => <option key={value} value={value}>{label}</option>)}
        </select></label>
        <label><select aria-label="범위" value={draft.project} onChange={e => setDraft({...draft, project:e.target.value})}>
          <option value="">모든 프로젝트</option>{projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
        </select></label>
        <button className="btn" disabled={!draft.target.trim()}>저장</button>
      </fieldset></form>
      {error.method === 'POST' && <p className="banner err" role="alert">{error.message}</p>}
      <AlertDialog className="stop-dialog" width={420} isOpen={!!remove} onOpenChange={open => {if (!open) setRemove(null)}}
        title="이 규칙을 지울까요?" description={remove ? [actions[remove.rule.action][0],remove.rule.target,effects[remove.rule.effect][0]].join(' ') : ''}
        cancelLabel="취소" actionLabel="지우기" isActionLoading={busy}
        onAction={() => remove && save('/api/permissions/'+remove.index, remove.rule, 'DELETE')}/>
    </>}
  </div>
}
