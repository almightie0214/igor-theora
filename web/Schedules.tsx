import { Fragment, useEffect, useState, type MouseEvent } from 'react'
import { conversationPath, projectName, request, taskPath, type Project } from './api'
import { compact, duration, soon } from './detail'
import { Icon } from './icons'
import { Loading } from './Loading'
import './mcp.css'
import { arrived, usePage } from './page'
import { briefly, outcome, wentWrong, type Run, type Schedule } from './schedule'
import { Specified } from './ScheduleCard'
import { ScheduleWindow } from './ScheduleWindow'
import './schedules.css'
import { withSecrets } from './Secret'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

const at = (id: number) => '/api/schedules/' + id
const took = ({started_at: from, ended_at: to}: Run) => { const ms = to ? Date.parse(to) - Date.parse(from) : 0; return ms >= 1000 ? duration(ms) : '' }

const kinds = {ask: say('묻기#질문'), task: 'Task'}

/** What runs by itself at set times, and how its turns went. */
export function Schedules({project, repo, projects, version, navigate}: {
  /** Only those of this project, unless it is empty. */ project: string
  /** Where a new one runs, unless another project is picked. */ repo: string; projects: Project[]; version: number; navigate: (path: string) => void
}) {
  const [own, setOwn] = useState(0), changed = () => setOwn(n => n + 1)
  const read = useRead<Schedule[]>('/api/schedules', version + own)
  const [open, setOpen] = useState(0), [editing, setEditing] = useState<Schedule | 'new'>()
  const {hash} = usePage()
  useEffect(() => { if (hash === '#new') { setEditing('new'); arrived() } }, [hash])
  const act = (done: Promise<unknown>) => done.then(changed, toastFailure)
  const list = read?.data?.filter(s => !project || s.repo === project)
  const run = (s: Schedule) => { setOpen(s.id); void act(request(at(s.id) + '/run', {})) }
  const drop = (s: Schedule) => act(request(at(s.id), undefined, undefined, 'DELETE').then(() => toast(say('예약을 지웠습니다'), () => act(request(at(s.id) + '/restore', {})))))
  const turn = (s: Schedule) => (e: MouseEvent) => { e.stopPropagation(); void act(request(at(s.id) + '/paused', {paused: !s.paused}, undefined, 'PUT')) }
  return <div className="schedules"><div className="top"><button type="button" className="btn" onClick={() => setEditing('new')}><Icon name="plus"/>{say('새 예약')}</button>
    {list?.some(s => !s.paused) && <span className="dim">{say('이 PC의 시각으로 돕니다. PC와 Theora가 켜져 있어야 합니다.')}</span>}</div>
    {read?.error && <p className="banner err" role="alert">{read.error}</p>}
    {!list ? !read?.error && <Loading/> : !list.length ? <p className="none">{say('정한 때에 도는 일이 없습니다. 대화에서 “매일 아침 9시에 밤사이 커밋을 정리해 줘”라고 해도 만들어집니다.')}</p> : <table>
      <thead><tr><th>{say('이름#열')}</th><th className="c">{say('종류')}</th><th className="c">{say('프로젝트#열')}</th><th className="c">{say('언제')}</th><th>{say('다음 차례')}</th><th className="last">{say('지난 차례')}</th><th/></tr></thead>
      <tbody>{list.map(s => {
        const shown = s.id === open, last = s.runs[0], press = () => setOpen(shown ? 0 : s.id)
        return <Fragment key={s.id}><tr className={'plan' + (s.paused ? ' off' : '')} onClick={press}>
          <td className="nm"><button type="button" aria-expanded={shown} onClick={e => { e.stopPropagation(); press() }}><span className="priv">{s.name}</span></button></td>
          <td className="c">{kinds[s.kind]}</td><td className="c"><span className="priv">{projectName(projects, s.repo)}</span></td><td className="c">{briefly(s.every)}</td>
          <td>{s.paused ? say('멈춤#예약') : s.next ? soon(s.next) : say('끝남#예약')}</td>
          <td className={'last' + (last && wentWrong(last) ? ' bad' : '')}>{last && outcome(last)}</td>
          <td><button type="button" className="sw" role="switch" aria-checked={!s.paused} aria-label={say('{name} 켜기', {name: s.name})} onClick={turn(s)}/></td></tr>
          {shown && <tr className="unfolded"><td colSpan={7}>
            <div className="dim narrow">{kinds[s.kind]} · <span className="priv">{projectName(projects, s.repo)}</span> · {briefly(s.every)}</div>
            <div className="says priv">{s.spec ? <Specified spec={s.spec}/> : withSecrets(s.body)}</div>
            <div className="runs">{s.runs.map(r => <div key={r.id}><time>{soon(r.at)}</time>
              {r.item ? <button type="button" className={'went' + (wentWrong(r) ? ' bad' : '')} onClick={() => navigate(s.kind === 'task' ? taskPath(r.item!) : conversationPath(r.item!))}>{outcome(r)}</button> : <span className={'went' + (wentWrong(r) ? ' bad' : '')}>{outcome(r)}</span>}
              {r.result === 'missed' && r === last && <button type="button" className="btn" onClick={() => run(s)}>{say('지금 돌리기')}</button>}
              <span className="dim">{took(r)}</span>{r.usage_error ? <span className="bad priv" role="alert">{say('사용량 확인 불가: {why}', {why: r.usage_error})}</span> :
                <span className="dim">{r.usage.new_input + r.usage.output > 0 && say('토큰 {n}', {n: compact(r.usage.new_input + r.usage.output)})}</span>}</div>)}</div>
            <div className="acts"><button type="button" className="btn" disabled={last?.result === 'running'} onClick={() => run(s)}>{say('지금 돌리기')}</button>
              <button type="button" className="btn" onClick={() => setEditing(s)}>{say('고치기#예약')}</button><button type="button" className="btn" onClick={() => void drop(s)}>{say('지우기')}</button></div></td></tr>}
        </Fragment>
      })}</tbody></table>}
    {editing && <ScheduleWindow of={editing === 'new' ? undefined : editing} repo={project || repo} projects={projects} close={() => setEditing(undefined)} saved={id => { setOpen(id); changed() }}/>}
  </div>
}
