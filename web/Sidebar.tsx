import { Fragment, useState, useEffect } from 'react'
import type { Account, Project, Task } from './api'
import type { Conversation } from './conversation'
import { isRunning, isStopped, taskPath, conversationPath } from './api'
import { Icon, IconButton } from './icons'
import type { Mode } from './theme'

function relative(at: string | null) {
  if (!at) return ''
  const minutes = Math.max(0, Math.floor((Date.now() - Date.parse(at)) / 60000))
  if (!minutes) return '방금'
  if (minutes < 60) return minutes + '분'
  if (minutes < 1440) return Math.floor(minutes / 60) + '시간'
  return Math.floor(minutes / 1440) + '일'
}

interface Props {
  conversations: Conversation[]; conversation: string; inbox: boolean; permissions: boolean
  project: string; projects: Project[]; selectProject: (project: string) => void
  tasks: Task[]; accounts: Account[]; current: string; unread: number
  navigate: (path: string) => void; collapse: () => void; find: () => void
  connection: string; online: boolean; mode: Mode; setMode: (mode: Mode) => void
}

export function Sidebar(props: Props) {
  const {tasks, project, current, navigate} = props
  const [settings, setSettings] = useState(false)
  useEffect(() => {
    if (!settings) return
    function outside(event: PointerEvent) {
      if (!(event.target instanceof Element && event.target.closest('.sfoot'))) setSettings(false)
    }
    function escape(event: KeyboardEvent) { if (event.key === 'Escape') setSettings(false) }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', escape)
    return () => { document.removeEventListener('pointerdown', outside); document.removeEventListener('keydown', escape) }
  }, [settings])
  const landed = tasks.filter(t => t.display_status === 'stopped' && t.end_reason === 'passed')
    .sort((a,b) => (b.ended_at || '').localeCompare(a.ended_at || '')).slice(0, 5)
  const groups = [
    {name: '멈춤', items: tasks.filter(isStopped), dot: 'ring err'},
    {name: '진행 중', items: tasks.filter(isRunning), dot: 'run pulse'},
    {name: '대기', items: tasks.filter(t => t.display_status === 'waiting'), dot: 'ring neu'},
    {name: '최근 착륙', items: landed, dot: 'ok'},
  ]
  const quota = props.accounts.flatMap(a => a.windows.filter(w => w.remaining_percent !== null)
    .map(w => [a.provider, a.account, w.label, '한도 ' + Math.round(w.remaining_percent!) + '%'].filter(Boolean).join(' '))).join(' · ')
  return <nav className="side" aria-label="옆 막대">
    <div className="proj"><IconButton name="side" label="옆 막대 접기" onClick={props.collapse} />
      <label className="pick"><select aria-label="프로젝트 고르기" value={project} onChange={e => props.selectProject(e.target.value)}>
        <option value="">전체</option>{props.projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
      </select><Icon name="down" /></label>
    </div>
    <button className={'srow big ' + (!current && !props.conversation && !props.inbox && !props.permissions ? 'cur' : '')} onClick={() => navigate('/')}><Icon name="newc"/><span className="t">새 대화</span></button>
    <button className="srow" onClick={props.find}><Icon name="search"/><span className="t">찾기</span><kbd className="kbd">Ctrl K</kbd></button>
    <button className={'srow ' + (props.inbox ? 'cur' : '')} onClick={() => navigate('/inbox')}><Icon name="inbox"/><span className="t">받은편지함</span><span className="cnt">{props.unread}</span></button>
    <div className="task-scroll"><div className="shead">Task</div>
      {groups.map(g => <Fragment key={g.name}><div className="shead group-name">{g.name}</div>
        {g.items.map(t => <Fragment key={t.id}>
          <button className={'srow ' + (t.id === current ? 'cur' : '')} title={t.id + ' ' + t.title}
            aria-current={t.id === current ? 'page' : undefined} onClick={() => navigate(taskPath(t.id,t.origin_conversation))}>
            <span className={'dot ' + g.dot}/><span className="t">{t.title || t.id}</span>
            <span className="r">{!t.origin_conversation && <span className="tagcli" title="CLI에서 등록">CLI</span>}{isStopped(t) ? (t.display_status === '끊김' ? '끊김' : '멈춤') + ' · ' + t.id :
              isRunning(t) ? '회차 ' + t.round : g.name === '대기' ? '대기' : ['착륙', relative(t.ended_at)].filter(Boolean).join(' · ')}
              {isRunning(t) && t.intervention_stage && <span className="dot warn s6" title="무진전 신호" aria-label="무진전 신호"/>}
            </span>
          </button>
          {isStopped(t) && <div className="sub" title={t.stop_reason || t.end_reason}>{t.stop_reason || t.end_reason || t.display_status}</div>}
        </Fragment>)}
      </Fragment>)}
      <div className="shead">대화</div>
      {props.conversations.slice(0,20).map(c => {
        const [dot, label] = c.status === 'working' ? ['run pulse','답하는 중'] : c.status === 'permission' ? ['warn','허락 기다림'] :
          c.status === 'error' ? ['err','오류'] : c.unread ? ['ok','새 답'] : ['ring neu',relative(c.active_at)]
        return <button key={c.id} className={'srow ' + (props.conversation === c.id ? 'cur' : '')} onClick={() => navigate(conversationPath(c.id))}>
          <span className={'dot ' + dot}/><span className="t">{c.title || c.id}</span><span className="r">{label}</span></button>
      })}
    </div>
    <div className="sfoot"><div className="line">
      <div className="srow status" role="status" title={props.connection}><span className={'dot ' + (props.online ? 'ok' : 'warn')}/><span className="t">{props.connection}</span></div>
      <IconButton name="gear" label="설정" aria-expanded={settings} onClick={() => setSettings(!settings)}/>
    </div>
    {settings && <div className="menu on card theme-menu" aria-label="설정">
      <button aria-current={props.permissions ? 'page' : undefined} onClick={() => { setSettings(false); navigate('/settings/permissions') }}><Icon name="lock"/>권한</button>
      {(['light','dark','system'] as const).map((mode, i) => <button key={mode} aria-pressed={mode === props.mode} onClick={() => { props.setMode(mode); setSettings(false) }}>
        <span className={'dot ' + (props.mode === mode ? 'run' : 'ring')}/>{['라이트','다크','시스템'][i]}
      </button>)}
    </div>}
    {quota && <div className="sub" title={quota}>{quota}</div>}</div>
  </nav>
}
