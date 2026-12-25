import { useContext } from 'react'
import { timeOf } from './detail'
import { IconButton } from './icons'
import { hidden } from './look'
import { tokenPath } from './McpLogins'
import { Leads, openOutside } from './open'
import { openUnder, type Line } from './PointMenu'
import './pull-request.css'
import { lookOf, usePullRequest } from './pulls'
import { hideSecrets, oneLine } from './Secret'
import { say } from './text'
import { copyAndSay, toast } from './Toast'

/** The pull request of the branch that a folder is on. Without one there is no line. */
export function PullLine({repo}: {repo: string}) {
  const {repository = '', pull, at, failed, old, refresh} = usePullRequest(repo), {go} = useContext(Leads)
  const reread = async () => { if (await refresh()) toast(say('다시 읽었습니다')) }
  const why = failed && (failed.why === 'token' ? say('GitHub 토큰을 다시 넣어야 합니다') : failed.why === 'access' ? say('이 토큰으로는 {name}를 볼 수 없습니다', {name: hidden(repository)})
    : failed.why === 'limit' ? failed.until ? say('GitHub 호출 한도에 걸렸습니다 · {time}에 풀림', {time: timeOf(failed.until)}) : say('GitHub 호출 한도에 걸렸습니다') : !pull && say('GitHub에서 읽지 못했습니다'))
  if (why) return <div className="pr told" title={hideSecrets(failed.said ?? '')}><span>{why}</span>{failed.why === 'token' || failed.why === 'access' ? <button type="button" className="btn" onClick={() => go(tokenPath(failed.server!), false)}>{say('설정')}</button>
    : !failed.until && <IconButton name="refresh" label={say('새로 고침')} onClick={() => void reread()}/>}</div>
  if (!pull) return null
  const {dot, words} = lookOf(pull), title = oneLine(pull.title)
  const lines: Line[] = [{name: say('GitHub에서 열기'), icon: 'ext', run: () => openOutside(pull.url)}, {name: say('주소 복사'), icon: 'copy', run: () => copyAndSay(pull.url, undefined, say('주소를 복사했습니다'))}, {name: say('새로 고침'), icon: 'refresh', run: reread}]
  return <div className={'pr' + (old || failed ? ' old' : '')}>
    <button type="button" className="go" title={hidden(title)} onClick={() => openOutside(pull.url)}><i className={'dot s6 ' + dot}/><b>#{pull.number}</b><span className="ell priv">{title}</span>
      {!failed && <span>{words.join(' · ')}</span>}{(failed || old) && <span className="when" title={failed && hideSecrets(failed.said ?? '')}>{failed ? say('{time}에 읽음 · 지금은 읽지 못했습니다', {time: timeOf(at!)}) : say('{time}에 읽음', {time: timeOf(at!)})}</span>}</button>
    <IconButton name="more" label={say('PR 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('PR 메뉴'), [lines])}/></div>
}
