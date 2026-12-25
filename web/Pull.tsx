import { useEffect, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { act } from './actions'
import { conversationEndpoint, request, statusOf } from './api'
import { moveArchive, withSides } from './Archive'
import { Counts } from './Changes'
import { changesPath, type AtWork } from './comparison'
import { isWorking, type Conversation, type LiveConversation, type View } from './conversation'
import { timeOf } from './detail'
import { Icon, IconButton } from './icons'
import { hidden } from './look'
import { useFilesChanged } from './projectEvents'
import { PushProject } from './Push'
import { oneLine } from './Secret'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'
import './worktree.css'

interface Side { branch: string; detached?: boolean; commits: number; files: number }
interface PullFile { path: string; added: number | null; deleted: number | null; /** The project's folder changed it too. */ both?: boolean; /** In the same lines. */ overlap?: boolean; /** And that is not committed. */ mine?: boolean }
interface Plan { from: Side; into: Side; files: PullFile[] | null; /** Takes a commit that merges both. */ joins?: boolean; sum: string; busy?: AtWork[] }
interface Pulled { at: string; files: number; unstaged?: boolean; /** Why it cannot be taken back. */ stays?: string }

const endpoint = (id: string) => conversationEndpoint(id) + '/pull'
const waits = (view: View) => !!view.pulling && !view.pulling.failed
/** Whether what the worktree of a conversation holds can be brought into the project's folder now. */
export const canPull = (view?: View): view is View => view?.worktree?.state === 'made' && !isWorking(view) && !waits(view)

async function undo(id: string) {
  await request(endpoint(id) + '/undo', {})
  toast(say('가져온 것을 되돌렸습니다'))
}
/** Tells what came, and which other conversations made way for it. Taking it back brings those back too. */
function tell(id: string, {files, unstaged}: Pulled, {done, sides} = {done: [] as string[], sides: 0}, stayed = 0) {
  toast(withSides([say('가져왔습니다'), say('파일 {n}개', {n: files}), unstaged && say('스테이지에 올린 것이 풀렸습니다'), done.length > 0 && say('나머지 대화 {n}개를 보관했습니다', {n: done.length}),
    stayed > 0 && say('작업 중이거나 답을 기다리는 {n}개는 남겼습니다', {n: stayed})].filter(Boolean).join(' · '), sides), async () => {
    await undo(id)
    const {error} = done.length ? await moveArchive('out', done) : {}
    if (error) throw new Error(error)
  })
}

const branchOf = ({branch, detached}: Side) => detached ? say('브랜치 아님 · {id}', {id: branch}) : branch
const left = (n: number) => n ? say('커밋 안 한 파일 {n}개', {n}) : say('커밋 안 한 파일 없음')

/** What a press does, in the words over the button. */
function outcome({from, into, joins}: Plan, overlaps: boolean, mine: boolean) {
  if (mine) return say('겹친 파일에 커밋하지 않은 변경이 있습니다. 그 파일만 커밋한 뒤 모델이 {b}의 새 커밋을 합치고 겹친 곳을 풉니다. 끝나면 가져옵니다.', {b: branchOf(into)})
  if (overlaps) return say('겹친 곳이 있어 그대로는 넣을 수 없습니다. 모델이 작업 사본에서 {b}의 새 커밋을 합치고 겹친 곳을 풉니다. 끝나면 가져옵니다.', {b: branchOf(into)})
  return [from.commits ? say('커밋 {n}개가 {b}에 들어가고, 커밋하지 않은 변경은 커밋하지 않은 채로 들어갑니다.', {n: from.commits, b: branchOf(into)}) : say('커밋하지 않은 채로 들어갑니다.'),
    joins && say('{b}에도 새 커밋이 있어 합치는 커밋이 하나 생깁니다.', {b: branchOf(into)})].filter(Boolean).join(' ')
}

/** Shows what would come into the project's folder, and brings it with one press. */
export function PullWindow({of: {id, worktree}, others, navigate, close}: {
  of: Pick<LiveConversation, 'id' | 'worktree'>; /** Those that got the same words. They are of no use once one was chosen. */ others: Conversation[]
  navigate: (path: string) => void; close: () => void
}) {
  const title = say('프로젝트 폴더로 가져오기'), path = endpoint(id)
  const [alone, setAlone] = useState(true)
  const [again, setAgain] = useState(0), [moved, setMoved] = useState(false), [busy, setBusy] = useState(false)
  const [message, setMessage] = useState(() => say('작업 사본과 합치기 전의 변경'))
  const read = useRead<Plan>(path, again), plan = read?.error ? undefined : read?.data, files = plan?.files ?? []
  const mine = files.filter(f => f.mine), overlaps = files.some(f => f.overlap), nothing = plan && !files.length && !plan.from.commits
  // The numbers are of the plan before while it is worked out again.
  const stale = useRef<string>(undefined), fresh = !!plan && plan.sum !== stale.current
  // What a press does is known only now. A message to change first keeps the focus from it.
  const button = useRef<HTMLButtonElement>(null), ready = fresh && !nothing && !mine.length
  useEffect(() => { if (ready) button.current?.focus() }, [ready])
  async function go() {
    if (!plan || busy) return
    setBusy(true)
    try {
      if (overlaps) await request(path + '/merge', {sum: plan.sum, message})
      else {
        const pulled = await request<Pulled>(path, {sum: plan.sum}), left = alone ? others.map(c => c.id) : []
        const {error, ...away} = left.length ? await moveArchive('in', left) : {done: [], sides: 0}
        tell(id, pulled, away, left.length - away.done.length)
        if (error) toastFailure(error)
      }
      close()
    } catch (e) {
      if (statusOf(e) !== 409) toastFailure(e)
      else { stale.current = plan.sum; setMoved(true); setAgain(n => n + 1) }
    } finally { setBusy(false) }
  }
  const label = mine.length ? say('커밋하고 합친 뒤 가져오기') : overlaps ? say('합친 뒤 가져오기') : say('가져오기#사본')
  return <Dialog isOpen width={640} className="mdlg pull-win" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2><IconButton name="close" label={say('닫기')} onClick={close}/></header>
    <div className="mb">{read?.error ? <p role="alert">{read.error}</p> : !plan ? <p className="dim" role="status">{say('두 폴더를 견주는 중…')}</p> : <>
      <div className="sides"><section><h3>{say('작업 사본')}</h3><b title={plan.from.branch}>{branchOf(plan.from)}</b>
        <small>{say('커밋 {n}개', {n: plan.from.commits})} · {left(plan.from.files)}</small>{!!files.length && <small><Counts of={files}/></small>}</section>
        <Icon name="arrow"/>
        <section><h3>{say('프로젝트 폴더')}</h3><b title={plan.into.branch}>{branchOf(plan.into)}</b>
        <small>{plan.into.commits ? say('새 커밋 {n}개', {n: plan.into.commits}) : say('새 커밋 없음')} · {left(plan.into.files)}</small></section></div>
      {!!files.length && <ul className="files">{files.map(f => <li key={f.path}><button type="button" title={f.path} onClick={() => { close(); navigate(changesPath(id, worktree!.origin ? 'base:' + worktree!.origin : 'work', {path: f.path})) }}>
        <span className="ell">{f.path}</span>{f.overlap ? <em className="bad">{say('겹침')}</em> : f.both && <em>{say('양쪽에서 바뀜')}</em>}<span className="n">{f.added === null ? say('바이너리') : <Counts of={[f]}/>}</span></button></li>)}</ul>}
      {moved && fresh && <p className="moved" role="status">{say('그사이 프로젝트 폴더가 바뀌었습니다. 다시 계산했습니다.')}</p>}
      <p>{nothing ? say('가져올 것이 없습니다.') : outcome(plan, overlaps, !!mine.length)}</p>
      {!!plan.busy?.length && <p className="dim">{say('프로젝트 폴더에서 작업 중: {names}', {names: plan.busy.map(at => hidden(oneLine(at.title) || at.id)).join(', ')})}</p>}
      {!!mine.length && <label className="s-field">{say('커밋 메시지')} · {mine.map(f => f.path).join(', ')}<input value={message} onChange={e => setMessage(e.target.value)} onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) void go() }}/></label>}
      {others.length > 0 && !nothing && !overlaps && <label className="ck"><input type="checkbox" checked={alone} onChange={e => setAlone(e.target.checked)}/>{say('나머지 대화 {n}개 보관', {n: others.length})}</label>}</>}</div>
    <footer>{busy && !overlaps && <span className="dim" role="status">{say('가져오는 중…')}</span>}<button type="button" className="btn" onClick={close}>{nothing || read?.error ? say('닫기') : say('취소')}</button>
      {!nothing && !read?.error && <button type="button" className="btn primary" ref={button} disabled={!fresh || busy || !!mine.length && !message.trim()} onClick={() => void go()}>{label}</button>}</footer>
  </Dialog>
}

/** Over the message box while the assistant merges both sides, and when they could not be brought together after. */
export function PullRow({view}: {view: View}) {
  const {id} = view, waiting = waits(view), path = endpoint(id)
  // The turn that merged pulls by itself: once it waits no more, the last pull is another one.
  useEffect(() => {
    if (!waiting) return
    const last = () => request<Pulled>(path + '/last')
    const before = last()
    return () => { before.then(async was => { const now = await last(); if (now.at !== was.at) tell(id, now) }).catch(() => {}) }
  }, [id, path, waiting])
  const stop = () => request(path + '/stop', {})
  if (!view.pulling) return null
  if (waiting) return <div className="quiet-row"><i className="dot work s6 pulse"/><span>{say('합치는 중 · 끝나면 가져옵니다')}</span>
    <button type="button" className="btn" onClick={() => void stop().then(() => toast(say('가져오기를 그만두었습니다. 모델은 계속 일합니다')), toastFailure)}>{say('취소')}</button></div>
  return <div className="quiet-row" role="alert"><i className="dot err s6"/><span><b>{say('가져오지 못했습니다')}</b> · {view.pulling.failed}</span>
    <button type="button" className="btn" onClick={() => { void stop().catch(toastFailure); act('pull') }}>{say('다시 보기')}</button>
    <IconButton name="close" label={say('닫기')} onClick={() => void stop().catch(toastFailure)}/></div>
}

/** In the window of the worktree: brings it, and tells of the last time with the way back and the way on to the remote. */
export function PullAgain({view, close}: {view: View; close: () => void}) {
  const changed = useFilesChanged(view.project), last = useRead<Pulled>(endpoint(view.id) + '/last', changed)?.data, was = last && Date.parse(last.at) > 0 ? last : undefined
  return <><button type="button" className="btn primary full" disabled={!canPull(view)} title={canPull(view) ? undefined : say('답이 끝난 뒤에 할 수 있습니다')} onClick={() => { close(); act('pull') }}>{say('프로젝트 폴더로 가져오기')}</button>
    {was && <><div className="pulled"><Icon name="check"/><span>{say('{at}에 가져왔습니다', {at: timeOf(was.at)})}{was.stays ? '. ' + was.stays : ' · ' + say('파일 {n}개', {n: was.files})}</span>
      {!was.stays && <button type="button" className="btn" onClick={() => { close(); void undo(view.id).catch(toastFailure) }}>{say('실행 취소')}</button>}</div><PushProject repo={view.project} version={changed} close={close}/></>}</>
}
