import { useContext } from 'react'
import { act } from './actions'
import { conversationEndpoint, conversationPath, request } from './api'
import type { Fork, Item, Origin, View } from './conversation'
import { draftOf } from './draft'
import { Icon } from './icons'
import { Leads } from './open'
import type { Line } from './PointMenu'
import { say } from './text'
import { toastFailure } from './Toast'

type Go = (address: string, apart: boolean) => void

/** Opens a new conversation that goes on from an answer, or without one from all, which it compacts first. apart: in a
 * worktree of its own, with the files as they were then. */
export async function forkOff(conversation: string, answer: number | undefined, go: Go, apart = false) {
  const {id} = await request<{id: string}>(conversationEndpoint(conversation) + '/fork', {answer, apart})
  go(conversationPath(id), true)
}

/** Puts an answer in the message box of the conversation that this one forked off, for the person to send. */
async function handBack({origin, title}: View, quote: string, go: Go) {
  const home = conversationEndpoint(origin!.id), draft = draftOf(origin!.id)
  await request(home) // An archived one comes back first.
  await draft.load()
  draft.change({comments: [...draft.comments(), {path: '', line: 0, range: '', quote, text: '', of: title}]})
  await draft.settle()
  go(conversationPath(origin!.id), false)
  if (!matchMedia('(pointer: coarse)').matches) requestAnimationFrame(() => act('box'))
}

/** What the menu of an answer offers for other conversations. Only what this one added goes back to the one it forked off. */
export const forkLines = (view: View, it: Item, text: string, go: Go): Line[] => [
  {name: say('여기서 새 대화로'), icon: 'branch', run: () => forkOff(view.id, it.id, go).catch(toastFailure)},
  ...view.playground ? [] : [{name: say('새 작업 사본에서'), icon: 'folders', run: () => forkOff(view.id, it.id, go, true).catch(toastFailure)} satisfies Line],
  ...view.origin && it.recorded_at > view.created_at ? [{name: say('원래 대화에 붙이기'), icon: 'back', run: () => handBack(view, text, go).catch(toastFailure)} satisfies Line] : []]

/** Tells over a conversation which one it forked off. */
export function ForkedOff({origin}: {origin: Origin}) {
  const {go} = useContext(Leads)
  return <button type="button" className="forked-off" onClick={() => go(conversationPath(origin.id) + (origin.event ? '#item-' + origin.event : ''), false)}>
    <Icon name={origin.carried ? 'fold' : 'branch'}/><span><span className="priv">{origin.carried ? say('‘{name}’에서 이어받음', {name: origin.title}) : say('‘{name}’에서 갈라 나옴', {name: origin.title})}</span>
      {origin.compacts && ' · ' + say('다음 말을 보내면 앞의 대화를 먼저 압축합니다')}</span></button>
}

/** Tells under an answer which conversations forked off there. */
export function Forks({of}: {of: Fork[]}) {
  const {go} = useContext(Leads)
  return of.map(({id, title}) => <button type="button" className="forks" key={id} onClick={() => go(conversationPath(id), false)}>
    <Icon name="branch"/><span>{say('갈라 나감')} · <span className="priv">{title}</span></span></button>)
}
