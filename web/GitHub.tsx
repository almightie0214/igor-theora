import { useContext } from 'react'
import type { View } from './conversation'
import { timeOf } from './detail'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { hidden } from './look'
import { gitHubPath, tokenPath } from './McpLogins'
import { Leads, openOutside } from './open'
import { refusal, reread } from './PullLine'
import { useGitHub, type Failed, type PullRequest, type WorkflowRun } from './pulls'
import { hideSecrets, oneLine } from './Secret'
import { say } from './text'

/** The first part of a place such as github.com/almond-lab/demo-kit. */
const hostOf = (place = '') => place.split('/')[0] || 'github.com'

/** Why the server that is on does not reach one part of GitHub, or no answer came. */
function failureWords(failed: Failed, repository: string, what: 'pulls' | 'runs') {
  const told = refusal(failed, repository)
  if (told) return told
  if (failed.why === 'unavailable') return what === 'pulls'
    ? say('GitHub 서버가 PR 도구를 제공하지 않습니다. 설정에서 서버 주소의 도구 묶음이나 GITHUB_TOOLSETS를 확인하세요.')
    : say('GitHub 서버가 Actions 도구를 제공하지 않습니다. 설정에서 서버 주소의 도구 묶음이나 GITHUB_TOOLSETS를 확인하세요.')
  return say('GitHub에서 읽지 못했습니다')
}

/** One part of the GitHub screen failed; what was read of that part before stays. */
function Failure({failed, place, repository, what, refresh}: {failed: Failed; place?: string; repository?: string; what: 'pulls' | 'runs'; refresh: () => Promise<boolean>}) {
  const {go} = useContext(Leads), fix = failed.why === 'token' || failed.why === 'access' || failed.why === 'unavailable'
  const to = (failed.why === 'token' || failed.why === 'access') && failed.server ? tokenPath(failed.server) : gitHubPath(hostOf(place))
  return <div className="pr told" title={hideSecrets(failed.said ?? '')}><span>{failureWords(failed, repository ?? place ?? '', what)}</span>
    {fix ? <button type="button" className="btn" onClick={() => go(to, false)}>{say('설정')}</button>
      : !failed.until && <IconButton name="refresh" label={say('새로 고침')} onClick={() => void reread(refresh)}/>}</div>
}

/** The open pull requests and running GitHub Actions of the repository of a folder, whatever branch the folder is on. */
export function GitHub({view}: {view: View}) {
  const {go} = useContext(Leads)
  // A cleared worktree has no folder to read origin from; the project folder is the same repository.
  const repo = view.worktree?.state === 'cleared' ? view.project : view.folder
  const {state, refresh} = useGitHub(repo)
  if (!repo) return <div className="instead"><Icon name="pr"/><b>{say('이 저장소의 origin이 GitHub에 있지 않습니다')}</b></div>
  if (!state) return <Loading/>
  if (state.off) return <div className="instead"><Icon name="pr"/><b>{say('GitHub 서버가 꺼져 있습니다')}</b>
    <button type="button" className="btn" onClick={() => go(gitHubPath(state.off!), false)}>{say('연결하기')}</button></div>
  const {place, repository, pulls = [], runs = [], pulls_at: pullsAt, runs_at: runsAt, pulls_failed: pullsFailed, runs_failed: runsFailed} = state
  if (!repository) {
    if (!pullsFailed && !runsFailed) return <div className="instead"><Icon name="pr"/><b>{say('이 저장소의 origin이 GitHub에 있지 않습니다')}</b></div>
    return <div className="pbody"><div className="prv gh"><Failure failed={(pullsFailed || runsFailed)!} place={place} what="pulls" refresh={refresh}/></div></div>
  }
  const base = 'https://' + place
  return <div className="pbody"><div className="prv gh">
    <div className="facts"><h3 className="priv">{hidden(repository)}</h3>
      <IconButton name="refresh" label={say('새로 고침')} onClick={() => void reread(refresh)}/></div>

    <h4>{say('열린 PR')}{pullsAt && <span className="dim">{say('{time}에 읽음', {time: timeOf(pullsAt)})}</span>}</h4>
    {pullsFailed && <Failure failed={pullsFailed} place={place} repository={repository} what="pulls" refresh={refresh}/>}
    {pulls.map(pull => <PullRow key={pull.number} pull={pull} fallback={base + '/pull/' + pull.number}/>)}
    {!pullsFailed && pulls.length === 0 && <p className="ck dim">{say('열린 PR이 없습니다')}</p>}

    <h4>{say('GitHub Actions')}{runsAt && <span className="dim">{say('{time}에 읽음', {time: timeOf(runsAt)})}</span>}</h4>
    {runsFailed && <Failure failed={runsFailed} place={place} repository={repository} what="runs" refresh={refresh}/>}
    {runs.map(run => <RunRow key={run.id} run={run} fallback={base + '/actions/runs/' + run.id}/>)}
    {!runsFailed && runs.length === 0 && <p className="ck dim">{say('진행 중이거나 대기 중인 실행이 없습니다')}</p>}
  </div></div>
}

function PullRow({pull, fallback}: {pull: PullRequest; fallback: string}) {
  const title = oneLine(pull.title), url = pull.url || fallback
  return <button type="button" className="ck" title={hidden(url)} onClick={() => openOutside(url)}>
    <i className={'dot s6 ' + (pull.state === 'draft' ? 'neu' : 'ok')}/><b>#{pull.number}</b>
    <span className="ell priv">{title}<small>{oneLine(pull.branch || '')} → {oneLine(pull.base)}</small></span>
    <Icon name="ext"/>
  </button>
}

function RunRow({run, fallback}: {run: WorkflowRun; fallback: string}) {
  const title = oneLine(run.name), waiting = run.status !== 'in_progress', url = run.url || fallback
  return <button type="button" className="ck" title={hidden(url)} onClick={() => openOutside(url)}>
    <i className={'dot s6 ' + (waiting ? 'neu' : 'run pulse')}/>
    <span className="ell priv">{title}{run.number && ` #${run.number}`}{run.branch && <small>{oneLine(run.branch)}</small>}</span>
    <small>{waiting ? say('대기 중') : say('진행 중')}</small>
    <Icon name="ext"/>
  </button>
}
