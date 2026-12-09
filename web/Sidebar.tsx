import { Fragment, type CSSProperties } from 'react'
import type { Account, Project, Task } from './api'
import { taskDot, type Conversation } from './conversation'
import { isRunning, isStopped, taskPath, conversationPath } from './api'
import { relative } from './detail'
import { ProjectTaskActions } from './ProjectTaskActions'
import { Icon, IconButton } from './icons'
import { isSection } from './route'
import { readPreference } from './layout'

interface Props {
  conversations: Conversation[]; conversation: string; inbox: boolean; settingsPage: string
  project: string; projects: Project[]; selectProject: (project: string) => void
  tasks: Task[]; accounts: Account[]; current: string; unread: number
  navigate: (path: string) => void; collapse: () => void; find: () => void
  connection: string; online: boolean
}

export function Sidebar(props: Props) {
  const {tasks, project, current, navigate} = props
  const liveTasks = tasks.filter(t => !t.archived)
  const landed = liveTasks.filter(t => t.display_status === 'stopped' && t.end_reason === 'passed')
    .sort((a,b) => (b.ended_at || '').localeCompare(a.ended_at || '')).slice(0, 5)
  const groups = [
    {name: '멈춤', items: liveTasks.filter(isStopped)},
    {name: '진행 중', items: liveTasks.filter(isRunning)},
    {name: '대기', items: liveTasks.filter(t => t.display_status === 'waiting')},
    {name: '최근 착륙', items: landed},
    {name: '보관', items: tasks.filter(t => t.archived)},
  ].filter(g => g.items.length)
  function openSettings() {
    const lastSection = readPreference('theora.settings.section')
    navigate('/settings/'+(isSection(lastSection) ? lastSection : 'accounts'))
  }
  const shown = props.accounts.flatMap(a => {
    if (a.auth_error) return [{a,text:a.account+' 인증 파일 오류'}]
    if (!a.logged_in) return [{a, text: a.provider+' 로그인 없음'}]
    const remaining = (a.windows || []).flatMap(w => w.remaining_percent === null ? [] : [w.remaining_percent])
    return remaining.length ? [{a, text: a.account+' '+Math.round(Math.min(...remaining))+'% 남음'}] : []
  })
  const quotas = shown.map(s => s.text)
  const quota = quotas.join(' · ')
  const idWidth = tasks.reduce((width, t) => Math.max(width, t.id.length), 3)
  return <nav className="side" aria-label="옆 막대">
    <div className="proj"><IconButton name="side" label="옆 막대 접기" onClick={props.collapse} />
      <label className="pick"><select aria-label="프로젝트 고르기" value={project} onChange={e => props.selectProject(e.target.value)}>
        <option value="">전체</option>{props.projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
      </select></label>
    </div>
    <button className={'srow big ' + (!current && !props.conversation && !props.inbox && !props.settingsPage ? 'cur' : '')} onClick={() => navigate('/')}><Icon name="newc"/><span className="t">새 대화</span></button>
    <button className="srow" onClick={props.find}><Icon name="search"/><span className="t">찾기</span><kbd className="kbd">Ctrl K</kbd></button>
    <button className={'srow ' + (props.inbox ? 'cur' : '')} onClick={() => navigate('/inbox')}><Icon name="inbox"/><span className="t">받은편지함</span>{props.unread > 0 && <span className="cnt">{props.unread}</span>}</button>
    <div className="task-scroll" style={{'--task-id-width': idWidth + 'ch'} as CSSProperties}>{groups.length > 0 && <div className="shead section">Task
      {project && <ProjectTaskActions key={project} tasks={tasks}/>}</div>}
      {groups.map(g => <Fragment key={g.name}><div className="shead group-name">{g.name}</div>
        {g.items.map(t => <button key={t.id} className={'srow ' + (t.id === current ? 'cur' : '')} title={t.id + ' ' + t.title}
            aria-current={t.id === current ? 'page' : undefined} onClick={() => navigate(taskPath(t.id,t.origin_conversation))}>
            <span className="task-id">{t.id}</span><span className="t">{t.title}</span>
            <span className="r">{t.archived ? '보관됨' : isRunning(t) ? '회차 ' + t.round : relative(t.display_status === 'waiting' ? t.registered_at : t.ended_at || t.last_event_at)}</span>
            <span className={'dot ' + taskDot(t)} title={isRunning(t) && t.intervention_stage ? '무진전 신호' : g.name}/>
          </button>)}
      </Fragment>)}
      {props.conversations.length > 0 && <div className="shead section">대화</div>}
      {props.conversations.slice(0,20).map(c => {
        const [dot, label] = c.status === 'working' ? ['run pulse','답하는 중'] : c.status === 'preparing' ? ['run pulse','준비 중'] : c.status === 'asking' ? ['warn',c.ask_kind === 'question' ? '답 기다림' : '허락 기다림'] :
          c.status === 'error' ? ['err','오류'] : c.unread ? ['ok','새 답'] : ['ring neu',relative(c.active_at)]
        return <button key={c.id} className={'srow ' + (props.conversation === c.id ? 'cur' : '')} onClick={() => navigate(conversationPath(c.id))}>
          <span className="t">{c.title || c.id}</span><span className="r">{c.archived ? '보관됨' : label}</span><span className={'dot ' + dot}/></button>
      })}
    </div>
    <div className="sfoot"><div className="line">
      <div className="srow status" role="status" title={props.connection}><span className={'dot ' + (props.online ? 'ok' : 'warn')}/><span className="t">{props.connection}</span></div>
      <IconButton name="gear" label="설정" onClick={openSettings}/>
    </div>
    <button className="srow quota-link" onClick={() => navigate('/settings/accounts')} title={quota || '계정'} aria-label={'계정'+(quota ? ' · '+quota : '')}>
      <Icon name="progress"/>
      <span className="quota-summary">{shown.length ? shown.map(({a, text}, i) => <Fragment key={a.account || a.provider}>
        {i > 0 && ' · '}<span>{!a.logged_in && <i className={'dot '+(a.auth_error ? 'err' : 'warn')}/>}{text}</span>
      </Fragment>) : '계정'}</span>
    </button></div>
  </nav>
}
