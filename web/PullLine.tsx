import { useContext } from 'react'
import { panelPath } from './api'
import type { View } from './conversation'
import { timeOf } from './detail'
import { IconButton } from './icons'
import { hidden } from './look'
import { tokenPath } from './McpLogins'
import { Leads, openOutside } from './open'
import { openUnder, type Line } from './PointMenu'
import './pull-request.css'
import { lookOf, usePullRequest, type Failed } from './pulls'
import { hideSecrets, oneLine } from './Secret'
import { say } from './text'
import { copyAndSay, toast } from './Toast'

export type Known = ReturnType<typeof usePullRequest>
export const reread = async (refresh: Known['refresh']) => { if (await refresh()) toast(say('다시 읽었습니다')) }

/** Why GitHub does not answer, empty when only it knows. */
export const refusal = ({why, until}: Failed, repository = '') => why === 'token' ? say('GitHub 토큰을 다시 넣어야 합니다') : why === 'access' ? say('이 토큰으로는 {name}를 볼 수 없습니다', {name: hidden(repository)})
  : why === 'limit' ? until ? say('GitHub 호출 한도에 걸렸습니다 · {time}에 풀림', {time: timeOf(until)}) : say('GitHub 호출 한도에 걸렸습니다') : ''

/** Why nothing can be read at GitHub, with what helps. Without words of its own, one that no answer came to only makes old what was read. */
export function PullFailure({of: {failed, repository, pull, refresh}}: {of: Known}) {
  const {go} = useContext(Leads)
  const why = failed && (refusal(failed, repository) || !pull && say('GitHub에서 읽지 못했습니다'))
  return why && <div className="pr told" title={hideSecrets(failed.said ?? '')}><span>{why}</span>{failed.why === 'token' || failed.why === 'access' ? <button type="button" className="btn" onClick={() => go(tokenPath(failed.server!), false)}>{say('설정')}</button>
    : !failed.until && <IconButton name="refresh" label={say('새로 고침')} onClick={() => void reread(refresh)}/>}</div>
}

/** When it was read, once that is some time ago. */
export const readAt = ({at, failed}: Known) => failed ? say('{time}에 읽음 · 지금은 읽지 못했습니다', {time: timeOf(at!)}) : say('{time}에 읽음', {time: timeOf(at!)})

/** The pull request of the branch that a conversation works on. Without one there is no line. */
export function PullLine({view}: {view: View}) {
  const known = usePullRequest(view.folder), {pull, failed, old, refresh} = known, {go} = useContext(Leads)
  if (failed && (!pull || failed.why !== 'offline' && failed.why !== 'refused')) return <PullFailure of={known}/>
  if (!pull) return null
  const {dot, words} = lookOf(pull), title = oneLine(pull.title)
  const lines: Line[] = [{name: say('GitHub에서 열기'), icon: 'ext', run: () => openOutside(pull.url)}, {name: say('주소 복사'), icon: 'copy', run: () => copyAndSay(pull.url, undefined, say('주소를 복사했습니다'))}, {name: say('새로 고침'), icon: 'refresh', run: () => reread(refresh)}]
  return <div className={'pr' + (old || failed ? ' old' : '')}>
    <button type="button" className="go" title={hidden(title)} onClick={() => go(panelPath(view.id, 'pr'), false)}><i className={'dot s6 ' + dot}/><b>#{pull.number}</b><span className="ell priv">{title}</span>
      {!failed && <span>{words.join(' · ')}</span>}{(failed || old) && <span className="when" title={failed && hideSecrets(failed.said ?? '')}>{readAt(known)}</span>}</button>
    <IconButton name="more" label={say('PR 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('PR 메뉴'), [lines])}/></div>
}
