import { useContext, type ReactNode } from 'react'
import { changesPath } from './comparison'
import type { View } from './conversation'
import { duration } from './detail'
import { Icon, IconButton } from './icons'
import { Link } from './Link'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { MergePull } from './MergePull'
import { NewPull } from './NewPull'
import { Leads, openOutside } from './open'
import { PullFailure, readAt, reread } from './PullLine'
import { lookOf, usePullRequest, type PullRequest as Pull } from './pulls'
import { oneLine } from './Secret'
import { say } from './text'
import { useKept } from './useKept'

const states = {open: say('열림'), draft: say('초안'), merged: say('병합됨'), closed: say('닫힘')}
const found = {failed: ['err', say('실패')], running: ['run pulse', say('도는 중')], ok: ['ok', say('통과')]} as const

/** The pull request of the branch that a conversation works on, as GitHub has it. */
export function PullRequest({view, archive}: {view: View; archive: () => Promise<void>}) {
  const known = usePullRequest(view.folder), {pull, branch, against, failed, read, refresh} = known, {go, write} = useContext(Leads)
  if (!read) return <Loading/>
  if (!pull) return failed ? <PullFailure of={known}/> : <NewPull view={view} known={known}/>
  const to = (path = '', line = 0) => go(changesPath(view.id, 'base:' + against, path ? {path, line} : {}), false)
  const {checks, threads, reviews} = pull, broken = checks.filter(c => c.state === 'failed'), unseen = (what: 'checks' | 'reviews') => pull.unseen?.includes(what)
  return <><PullFailure of={known}/><div className="pbody"><div className="prv">
    <h3><span className="priv">{oneLine(pull.title)}</span> <span className="dim">#{pull.number}</span></h3>
    <div className="facts"><b><i className={'dot s6 ' + lookOf(pull).dot}/>{states[pull.state]}</b><code className="priv">{branch} → {pull.base}</code><span>{pull.by}</span><span>{say('커밋 {n}개', {n: pull.commits})}</span></div>
    <div className="facts"><span className="dim">{readAt(known)}</span><IconButton name="refresh" label={say('새로 고침')} onClick={() => void reread(refresh)}/>
      <button type="button" className="btn" onClick={() => to()}>{say('변경 보기')} <span className="plus">+{pull.added}</span> <span className="minus">−{pull.removed}</span></button>
      <button type="button" className="btn" onClick={() => openOutside(pull.url)}><Icon name="ext"/>{say('GitHub에서 열기')}</button></div>
    {(checks.length > 0 || unseen('checks')) && <h4>{say('검사#여럿')}{broken.length > 0 && <button type="button" className="btn" onClick={() => write(say('PR #{n}에서 실패한 검사 {m}개를 GitHub에서 읽고 고쳐 줘', {n: pull.number, m: broken.length}))}>{say('고치라고 하기')}</button>}</h4>}
    <Checks of={pull} keep={'checks of ' + view.id}/>
    {unseen('checks') && <p className="ck dim">{say('이 토큰으로는 검사를 모두 볼 수 없습니다')}</p>}
    {(reviews.length > 0 || threads.length > 0 || unseen('reviews')) && <h4>{say('리뷰')}{threads.length > 0 && <button type="button" className="btn" onClick={() => write(say('PR #{n}에 풀리지 않은 리뷰 댓글 {m}개를 GitHub에서 읽고, 고친 뒤 답을 달아 줘', {n: pull.number, m: threads.length}))}>{say('답하고 고치라고 하기')}</button>}</h4>}
    {reviews.map(({by, approve, url}) => <Row key={by} url={url || pull.url} dot={approve ? 'ok' : 'err'} name={by} about={approve ? say('승인함') : say('변경을 요청함')}/>)}
    {threads.map(({path, line, said}, i) => <div className="note" key={i}><button type="button" className="link priv" onClick={() => to(path, line)}>{path}{line ? ':' + line : ''}</button>
      {said.map(({by, text}, i) => <div key={i}><b>{by}</b><div className="priv"><Markdown text={shown(text)}/></div></div>)}</div>)}
    {unseen('reviews') && <p className="ck dim">{say('이 토큰으로는 리뷰를 모두 볼 수 없습니다')}</p>}
    <Body text={shown(pull.body ?? '')} keep={'body of ' + view.id}/>
  </div></div>{(pull.state === 'open' || pull.state === 'draft') && <MergePull key={pull.number} pull={pull} known={known} archive={archive}/>}</>
}

/** What GitHub shows of a text: a note to those who write one is none of it. */
const shown = (text: string) => text.replace(/<!--[\s\S]*?-->/g, '').trim()

/** The checks that ask for something first. Those that passed are folded. */
function Checks({of: {checks, url}, keep}: {of: Pull; keep: string}) {
  const [open, setOpen] = useKept(keep, false), passed = checks.filter(c => c.state === 'ok')
  const rows = (state: Pull['checks'][number]['state']) => checks.filter(c => c.state === state).map((c, i) => <Row key={state + i} url={c.url || url + '/checks'} dot={found[state][0]} name={c.name} about={found[state][1] + (c.seconds ? ' · ' + duration(c.seconds * 1000) : '')}/>)
  return <>{rows('failed')}{rows('running')}{passed.length > 0 && <Fold open={open} turn={setOpen}>{say('통과한 검사 {n}개', {n: passed.length})}</Fold>}{open && rows('ok')}</>
}

function Body({text, keep}: {text: string; keep: string}) {
  const [open, setOpen] = useKept(keep, false)
  if (!text) return null
  return <><h4>{say('본문')}</h4>{open ? <div className="written priv"><Markdown text={text}/></div> : <Fold open={false} turn={setOpen}><span className="priv">{oneLine(text.split('\n')[0].replace(/^#+ /, ''))}</span></Fold>}</>
}

const Fold = ({open, turn, children}: {open: boolean; turn: (open: boolean) => void; children: ReactNode}) =>
  <button type="button" className="ck" aria-expanded={open} onClick={() => turn(!open)}><Icon name={open ? 'down' : 'chev'}/><span className="ell">{children}</span></button>
const Row = ({url, dot, name, about}: {url: string; dot: string; name: string; about: string}) =>
  <Link to={{kind: 'web', address: url}} className="ck"><i className={'dot s6 ' + dot}/><span className="ell">{name}</span><small>{about}</small></Link>
