import { useState } from 'react'
import { AccountDialog, type AddStep } from './AccountDialog'
import { accountTitle, conversationEndpoint, errorText, request, subscriptionName, type Account, type AccountList } from './api'
import type { Failure, View } from './conversation'
import { dayLabel, soon, timeOf } from './detail'
import { bringBack } from './discard'
import { Icon } from './icons'
import { ErrorBand } from './Panel'
import { hidden, useLook } from './look'
import { useNow } from './Quota'
import { say } from './text'
import { toastFailure } from './Toast'

type Stuck = NonNullable<Failure['accounts']>[number]

const at = (stamp: string) => new Date(stamp).toDateString() === new Date().toDateString() ? timeOf(stamp) : dayLabel(stamp) + ' ' + timeOf(stamp)

/** What keeps one account from answering. */
function why(stuck: Stuck, account: Account | undefined, name: string) {
  switch (stuck.kind) {
    case 'quota': return say('{name} 계정의 한도가 찼습니다.', {name}) + (stuck.opens_at ? ' ' + say('{time}에 풀립니다.', {time: at(stuck.opens_at)}) : '')
    case 'credit': return say('{name} 계정의 잔액이 부족합니다.', {name})
    case 'access': return say('{name} 계정에 이 모델을 쓸 권한이 없습니다.', {name})
    default: return account && (account.kind === 'subscription' || account.kind === 'cli') ? say('{name} 계정의 로그인이 만료되었습니다.', {name}) : say('{name} 계정의 인증이 거부되었습니다.', {name})
  }
}

function told(stuck: Stuck[], list?: AccountList) {
  const first = stuck.filter(s => s.opens_at).toSorted((a,b) => Date.parse(a.opens_at!) - Date.parse(b.opens_at!))[0]
  if (stuck.length > 1 && first && stuck.every(s => s.kind === 'quota'))
    return say('모든 계정의 한도가 찼습니다. {time}에 {name} 계정이 가장 먼저 풀립니다.', {time: at(first.opens_at!), name: hidden(accountTitle(list,first))})
  return stuck.map(s => why(s, list?.accounts.find(a => a.provider === s.provider && a.account === s.account), hidden(accountTitle(list,s)))).join(' ')
}

/** Where a person signs in again, by how the account connects. */
function signIn(list: AccountList, provider: string, account?: Account): AddStep {
  const p = list.providers.find(p => p.id === provider)
  if (!p || provider.startsWith('acp:')) return {page: 'providers'}
  if (p.transport === 'cli') return {page: 'cli', provider}
  if (subscriptionName(provider)) return {page: 'subscription', provider}
  return {page: account?.kind === 'service_account' ? 'service' : 'key', provider}
}

interface Stopped { view: View; accounts?: AccountList; version: number; refresh: () => void }
/** Why the conversation stopped, with what to do next: sign in while no account can answer for want of it, try again, or have
 * it go on by itself when the first account opens again. */
export function useChatError({view, accounts, version, refresh}: Stopped) {
  const [step,setStep] = useState<AddStep>()
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  const now = useNow()
  useLook()
  const failure = view.failure, stuck = failure?.accounts ?? []
  const refused = stuck.find(s => s.kind === 'auth')
  const group = (provider: string) => accounts?.providers.find(p => p.id === provider)?.group
  const groups = [view.model.provider,...stuck.map(s => s.provider)].map(group)
  const blocked = (a: Account) => stuck.some(s => s.kind !== 'auth' && s.provider === a.provider && s.account === a.account && !(Date.parse(s.opens_at ?? '') <= now))
  const ready = accounts?.accounts.some(a => a.logged_in && !a.auth_error && !a.rejection && groups.includes(group(a.provider)) && !blocked(a))
  const login = !!accounts && (failure?.kind === 'auth' || !!refused) && !ready
  const opens = stuck.flatMap(s => s.opens_at ? [s.opens_at] : []).toSorted((a,b) => Date.parse(a) - Date.parse(b))[0]
  async function retry(how = '/retry', method = 'POST') {
    setBusy(true); setError('')
    try {await request(conversationEndpoint(view.id)+how,{},undefined,method); refresh()}
    catch (e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  const raw = failure?.raw || view.error || say('대화 오류')
  if (view.resumes) return {
    raw, resumes: true, stage: '', text: error || say('{time}에 이어 합니다', {time: soon(view.resumes)}),
    button: <button type="button" className="btn" disabled={busy} onClick={() => void retry('/retry','DELETE')}>{say('취소')}</button>,
  }
  return {
    raw, text: error || (stuck.length ? told(stuck,accounts) + (failure?.held ? ' ' + say('읽기만 하는 동안에는 명령을 스스로 실행하는 연결로 넘어가지 않습니다.') : '') : raw),
    stage: login && !stuck.some(s => s.kind !== 'auth') ? say('로그인') : failure?.kind && !['console','rewind','folder'].includes(failure.kind) ? say('모델 요청') : say('대화#하나'),
    button: failure?.kind === 'rewind' ? failure.undo && <button type="button" className="btn" onClick={() => void bringBack(view.id,{n: failure.undo!}).then(refresh,toastFailure)}>{say('파일 되살리기')}</button>
      : <>{failure?.kind === 'folder' && !view.origin && <button type="button" className="btn" disabled={busy} onClick={() => void retry('/in-project')}>{say('프로젝트 폴더에서 하기')}</button>}
      {!view.side && opens && Date.parse(opens) > now && <button type="button" className="btn" disabled={busy} onClick={() => void retry('/retry','PUT')}>{say('{time}에 이어 하기', {time: soon(opens)})}</button>}
      <button type="button" className="btn" disabled={busy} onClick={() => login ? setStep(signIn(accounts,refused?.provider ?? view.model.provider,accounts.accounts.find(a => a.account === refused?.account))) : void retry()}>
      {login ? say('다시 로그인') : say('다시 시도')}</button></>,
    dialog: step && <AccountDialog initial={step} login={accounts?.login} version={version} refresh={refresh} providers={accounts!.providers} close={() => setStep(undefined)}
      registered={() => {setStep(undefined); refresh()}}/>,
  }
}

export function ChatError(props: Stopped) {
  const {raw, resumes, text, stage, button, dialog} = useChatError(props)
  return resumes ? <div className="quiet-row"><Icon name="record"/><span>{text}</span>{button}</div> : <><ErrorBand stage={stage} text={text} source={raw}>{button}</ErrorBand>{dialog}</>
}
