import { useState } from 'react'
import { Icon } from './icons'
import { hidden } from './look'
import { ConfirmAction } from './Modal'
import { openUnder } from './PointMenu'
import { refusal, type Known } from './PullLine'
import { holds, type PullRequest } from './pulls'
import { say } from './text'
import { toast, toastFailure, toastNext } from './Toast'

const ways = [['merge', say('병합 커밋으로 병합')], ['squash', say('하나로 합쳐 병합')], ['rebase', say('다시 쌓아 병합')]] as const

/** Under an open pull request: merges it into the branch that it is for, once the person is sure, or says what keeps it from that. */
export function MergePull({pull, known: {repository, write}, archive}: {pull: PullRequest; known: Known; archive: () => Promise<void>}) {
  const [way, setWay] = useState<(typeof ways)[number]>(ways[0]), [asked, setAsked] = useState<PullRequest>(), [busy, setBusy] = useState(false), [moved, setMoved] = useState(false)
  const draft = pull.state === 'draft', held = draft ? say('초안입니다') : holds(pull), count = (state: string) => pull.checks.filter(c => c.state === state).length, failed = count('failed'), running = count('running')
  const words = moved ? say('새 커밋이 올라왔습니다. 다시 읽었습니다.') : [held, failed && say('검사 {n}개 실패', {n: failed}), running && say('검사 {n}개 남음', {n: running})].filter(Boolean).join(' · ')
  /** Does what was pressed, and gives what is there then unless GitHub refused. */
  async function ask(what: '/merge' | '/finish', wish: object) {
    setBusy(true)
    setMoved(false)
    try {
      const {refused, pull} = await write(what, wish)
      if (refused?.why === 'moved') setMoved(true)
      else if (refused && pull?.state !== 'merged') toastFailure([refusal(refused, repository), refused.said].filter(Boolean).join(' · ') || say('GitHub가 답하지 않았습니다'))
      else return pull
    } catch (e) { toastFailure(e) }
    finally { setBusy(false) }
  }
  async function merge({number, commit}: PullRequest) {
    const after = await ask('/merge', {number, commit, how: way[0]})
    if (after) toastNext(say('병합했습니다 · #{n}', {n: number}), say('이 대화 보관'), archive)
  }
  return <div className="pr-do"><span role="status">{words}</span>
    {draft ? <button type="button" className="btn" disabled={busy} onClick={() => void ask('/finish', {number: pull.number}).then(after => { if (after) toast(say('초안을 풀었습니다')) })}>{say('초안 풀기')}</button>
      : <div className="nbtn"><button type="button" className="btn" disabled={busy || !!held} onClick={() => setAsked(pull)}>{busy ? say('병합하는 중') : way[1]}</button>
        <button type="button" className="btn" disabled={busy || !!held} aria-label={say('다르게 병합')} title={say('다르게 병합')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('다르게 병합'), [ways.map(one => ({name: one[1], chosen: one === way, run: () => setWay(one)}))])}><Icon name="down"/></button></div>}
    {asked && <ConfirmAction action="pr" label={say('병합')} title={say('{name}에 병합할까요?', {name: hidden(asked.base)})} close={() => setAsked(undefined)} confirm={() => void merge(asked)}
      description={say('커밋 {n}개가 들어갑니다. 되돌리려면 GitHub에서 되돌리는 PR을 따로 만들어야 합니다.', {n: asked.commits})}/>}</div>
}
