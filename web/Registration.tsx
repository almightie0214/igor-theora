import { createElement } from 'react'
import { projectName } from './api'
import { ruleActions, type Pending, type Registration } from './conversation'
import { byteSize } from './detail'
import { oneLine } from './Secret'
import { locale, say } from './text'

/** Why a Task registration asks, and where it was asked. */
function Why({p}: {p: Pending}) {
  return <>
    {p.reason && <div>{p.reason}</div>}
    {p.rule && <div>{ruleActions[p.rule.action][0]} <code>{p.rule.target}</code>{' '}{say('묻기 규칙')}</div>}
    {p.dir && <div>{say('작업 폴더')}{' '}<code>{p.dir}</code></div>}
  </>
}

export function BasePushNotice({task, className}: {task: Registration; className?: string}) {
  const {spec, base_push: push} = task
  if (!push) return null
  return <p className={className}>{say('origin에 {base} 브랜치가 없으면 먼저 push합니다 (커밋 {commit})', {base: spec.base, commit: push.commit})}
    {push.count && <> · {say('받아 둔 기록으로 어림해 커밋 {n}개', {n: Number(push.count)})}</>}</p>
}

/** All that a Task was asked to do, and what registering it makes. */
export function Specification({p, task, repo}: {p: Pending; task: Registration; repo: string}) {
  const {spec, repo_init: made, human_words: words} = task
  function section(label: string, values?: string[] | null, mark?: 'list' | 'code') {
    if (!values?.length) return null
    const rows = values.map((value, i) => createElement(mark === 'list' ? 'li' : 'p', {key:i, className:'source-text'}, mark === 'code' ? <code>{value}</code> : value))
    return <><h3>{label}</h3>{mark === 'list' ? <ul>{rows}</ul> : rows}</>
  }
  return <div className="registration-spec">
    {task.refused && <p className="refused">{task.refused}</p>}
    {spec.repo !== repo && <h3>{say('프로젝트#하나')}</h3>}
    {made ? <>
      <div>{say('git 저장소가 아님')}{' · '}<code>{made.folder}</code></div>
      <div>{say('폴더 안 파일 {files}개 · {size}', {files: made.files.toLocaleString(locale), size: byteSize(made.bytes)})}</div>
      <h3>{say('등록하면')}</h3>
      {made.steps.map((step, i) => <div key={step}>{i + 1}. {step}</div>)}
      <div>{say('하지 않음 · 전역 git 설정 변경, 폴더 밖 쓰기')}</div>
    </> : spec.repo !== repo && <code>{spec.repo}</code>}
    {section(say('바라는 결과'),[spec.outcome])}
    {!!spec.criteria?.length && <><h3>{say('완료 기준')}</h3><ol>{spec.criteria.map((c,i) =>
      <li key={i} className="source-text">{c.text} <span className="tag">{c.verify === 'auto' ? say('자동 검사') : say('리뷰')}</span></li>)}</ol></>}
    {section(say('범위 밖'),spec.out_of_scope,'list')}
    {section(say('제약'),spec.constraints,'list')}
    {section(say('설계서'),spec.design,'code')}
    {section('base',[spec.base],'code')}
    <BasePushNotice task={task}/>
    {section(say('근거 사람 원문 순번'),words?.length ? [words.join(', ')] : null)}
    <div className="registration-why"><Why p={p}/></div>
    {task.contract_name && <details className="blk"><summary>{say('프로젝트 계약 · {contract_name}', {contract_name: task.contract_name})}</summary><pre className="blkbody source-text">{task.contract_text}</pre></details>}
    {task.gate_text && <details className="blk"><summary>{say('검사 정의 · theora.gate.json')}</summary><pre className="blkbody source-text">{task.gate_text}</pre></details>}
  </div>
}

/** Several Tasks on one card. Each can be taken out, and the name shows its specification in the panel. */
export function Registrations({tasks, repo, skipped, skip, open}: {tasks: Registration[]; repo: string; skipped: number[]; skip: (skipped: number[]) => void; open: (i: number) => void}) {
  return <div className="registering">{tasks.map((task,i) => <div key={i}>
    <input type="checkbox" aria-label={oneLine(task.spec.title)} disabled={!!task.refused} checked={!task.refused && !skipped.includes(i)}
      onChange={e => skip(e.target.checked ? skipped.filter(j => j !== i) : [...skipped,i])}/>
    <button type="button" title={say('누르면 명세가 보입니다')} onClick={() => open(i)}>{task.spec.title}</button>
    <small>{task.spec.repo !== repo && <><span className="priv">{projectName([], task.spec.repo)}</span>{' · '}</>}{task.repo_init && <>{say('저장소를 새로 만듦')}{' · '}</>}{task.spec.base}
      {task.base_push?.untracked && <> · {say('origin에 없으면 먼저 push')}</>}</small>
    {task.refused && <p>{say('등록할 수 없음 · {why}', {why: task.refused})}</p>}
  </div>)}</div>
}
