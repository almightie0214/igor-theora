import { useEffect, useMemo, useRef, useState } from 'react'
import { errorText, type AccountList } from './api'
import { chatModels, companyLimits, ModelList, offeredModel, useChatModels, type Target } from './ChatModel'
import type { AddComment } from './Code'
import { rangeName, type ChangedFile } from './comparison'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { Modal } from './Modal'
import { targetLabel } from './models'
import './review.css'
import { withSecrets } from './Secret'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useKept } from './useKept'
import { useRead } from './useRead'
import { levelNames, settle, startReview, stopReview, type Finding, type Review, type Reviewed } from './useReview'
import { VisibleClock } from './VisibleClock'
import { RetryLine, WorkTime } from './Working'

/** The review under way, why one failed, and the last one: what it says of the changes and the order to read them in. */
export function ReviewHead({conversation, reviewed: {run, review, close}, range, files, choose, open}: {
  conversation: string; reviewed: Reviewed; /** What the view compares. */ range: string; files: ChangedFile[]
  choose: (range: string) => void; open: (path: string) => void
}) {
  const [folded, fold] = useKept('folded review ' + conversation, false)
  const model = ({model, provider}: {model: string; provider: string}) => <span className="dim ell" title={provider + '/' + model}>{targetLabel({model, provider})}</span>
  const place = (of: string) => of !== range && <button type="button" className="rvrange" title={say('이 범위로 가기')} onClick={() => choose(of)}>{rangeName(of)}</button>
  const has = (path: string) => files.some(f => f.path === path), here = review?.range === range
  const left = here ? review.findings.filter(f => f.level === 'important' && !f.state && has(f.path)).length : 0, order = review?.order.filter(has) ?? []
  return <>
    {run && !run.failed && <div className="rv"><i className="dot s6 run pulse"/><b role="status">{say('검토 중')}</b>{model(run)}{place(run.range)}
      <VisibleClock active><span className="dim said">{run.retry ? <RetryLine {...run.retry}/> : <WorkTime since={run.at}/>}</span></VisibleClock><span className="gap"/>
      <IconButton name="stop" label={say('검토 멈추기')} onClick={() => void stopReview(conversation)}/></div>}
    {run?.failed && <div className="rv failed" role="alert"><div><b>{say('검토하지 못했습니다')}</b><p>{withSecrets(run.failed)}</p></div>
      <IconButton name="close" label={say('닫기')} onClick={() => close(run.at)}/></div>}
    {review && <div className="rv done">
      {here ? <button type="button" className="rvh" aria-expanded={!folded} onClick={() => fold(!folded)}><Icon name={folded ? 'chev' : 'down'}/><b>{say('검토')}</b>{model(review)}
        {left > 0 && <span className="lv err">{say('중요 {n}개 남음', {n: left})}</span>}</button>
        : <div className="rvh"><b>{say('검토')}</b>{model(review)}{place(review.range)}</div>}
      <IconButton name="close" label={say('검토 닫기')} onClick={() => close(review.at)}/>
      {here && !folded && <div className="rvb"><Markdown text={review.summary}/>
        {order.length > 0 && <div className="reading">{say('읽을 순서')}{order.map((path, i) => <button type="button" key={path} title={path} onClick={() => open(path)}>{i + 1}. {path.split('/').pop()}</button>)}</div>}</div>}
    </div>}
  </>
}

/** What a review says of a file, by the place of each finding in it that the person did nothing with yet. */
export interface FileReview {
  about?: string; mechanical?: boolean
  /** The file is another one since. */
  old: boolean
  findings: [n: number, finding: Finding][]
  /** Not where the change is only looked at. */
  settle?: (n: number, state: 'fix' | 'skip') => void
}

/** What a review says of a file of the comparison it is of. */
export function reviewOf(conversation: string, review: Review | undefined, range: string, {path, sum}: ChangedFile, add?: AddComment): FileReview | undefined {
  const file = review?.range === range ? review.files[path] : undefined
  if (!review || !file) return
  const keep = (n: number, state: 'fix' | 'skip' | '') => settle(conversation, review.at, n, state)
  return {about: file.about, mechanical: file.mechanical, old: file.sum !== sum, findings: [...review.findings.entries()].filter(([, f]) => f.path === path && !f.state), settle: add && ((n, state) => {
    const {line, quote = '', text} = review.findings[n]
    if (state === 'fix') add({path, line, range, quote, text})
    keep(n, state).then(() => { if (state === 'skip') toast(say('지적을 넘겼습니다'), () => keep(n, '')) }, toastFailure)
  })}
}

/** One of them. line: where it is, when it does not stand under its line. */
export function Note({of: [n, {level, line, text}], review: {old, settle}, apart}: {of: [number, Finding]; review: FileReview; apart?: boolean}) {
  const [name, look] = levelNames[level]
  return <div className={old ? 'fnote old' : 'fnote'} role="note"><div><span className={'lv ' + look}>{name}</span>
    {apart && line > 0 && <span className="dim">{say('{n}번째 줄', {n: line})}</span>}{old && <span className="dim">{say('검토 뒤에 바뀜')}</span>}<Markdown text={text}/></div>
    {settle && <span className="acts"><button type="button" className="btn" onClick={() => settle(n, 'fix')}>{say('고치기')}</button><button type="button" className="btn" onClick={() => settle(n, 'skip')}>{say('넘기기')}</button></span>}</div>
}

/** Asks which model reviews the changes. The one that reviews Tasks stands first, or else the one of the conversation. */
export function ReviewPick({conversation, range, current, accounts, close}: {conversation: string; range: string; current: Target; accounts?: AccountList; close: () => void}) {
  const used = useChatModels(0), roles = useRead<{roles: {reviewer: Target[]}}>('/api/settings/roles', 0), models = used?.data?.models ?? []
  const [error, setError] = useState(''), [asking, setAsking] = useState(false), limits = useMemo(() => companyLimits(accounts), [accounts])
  async function start(model: Target) {
    if (asking) return
    setAsking(true)
    setError('')
    try {
      await startReview(conversation, range, model)
      close()
    } catch (e) { setError(errorText(e)); setAsking(false) }
  }
  const ready = !!used && !!roles, box = useRef<HTMLDivElement>(null)
  // The window opened ahead of its list, which takes the focus when it comes.
  useEffect(() => { if (ready) box.current!.querySelector<HTMLElement>('[data-autofocus]')?.focus() }, [ready])
  const reviewer = roles?.data?.roles.reviewer.map(t => offeredModel(models, t)).find(t => !!t), first = reviewer ?? offeredModel(models, current)
  const {groups, recent} = chatModels(models, first, [], t => void start(t)), failed = error || used?.error || roles?.error
  return <Modal title={say('검토 받기') + ' · ' + rangeName(range)} close={close}><div className="rvpick" ref={box}>
    <p className="dim">{say('고른 모델은 이 변경을 읽기만 하고 설명과 지적을 남깁니다. 대화의 앞 내용은 보내지 않습니다.')}</p>
    {failed && <div className="interp" role="alert">{withSecrets(failed)}</div>}
    {ready ? <ModelList groups={groups} recent={recent} head={reviewer ? say('Task 검토 모델') : say('이 대화의 모델')} limits={limits}/> : <Loading/>}</div></Modal>
}
