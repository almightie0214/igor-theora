import { Fragment, useEffect, useReducer, useState } from 'react'
import { act, actions, available, useActions, type ActionId } from './actions'
import { Popover } from '@astryxdesign/core/Popover'
import { conversationEndpoint, errorText, request } from './api'
import type { View } from './conversation'
import { compact } from './detail'
import { CopyButton, Icon } from './icons'
import { Loading } from './Loading'
import { Modal } from './Modal'
import { withSecrets } from './Secret'
import { dollars, uncostly } from './Prices'
import { say } from './text'
import { toast } from './Toast'
import { contextParts, headName, leftOut, type HeadPart, type Transcript } from './transcript'
import { useRead } from './useRead'

// Notes take a few thousand tokens themselves, so less than this is not worth a request.
const worthwhile = 5000

async function pack(conversation: string, keep = '') {
  try { if ((await request<{later: boolean}>(conversationEndpoint(conversation) + '/compact', {keep})).later) toast(say('다음 요청 전에 압축합니다')) }
  catch (e) { toast(errorText(e)) }
}

/** What the model read of one part. */
function PartText({conversation, part: {of, name}, close}: {conversation: string; part: Shown; close: () => void}) {
  const read = useRead<{text: string}>(conversationEndpoint(conversation) + '/context/text?' + new URLSearchParams({kind: of.kind, name: of.name ?? ''}), 0), text = read?.data?.text
  return <Modal title={name} width="47.5rem" close={close}>{read?.error ? <div role="alert">{read.error}</div> : text === undefined ? <Loading/> :
    <div className="part-text"><CopyButton text={text} label={say('복사')}/><pre tabIndex={0}>{withSecrets(text)}</pre></div>}</Modal>
}

// Below this, reading it all again costs too little to say.
const large = 50000
/** Says that the next word pays for all of the context again, when the provider has forgotten it by now. */
function coldWords({context, status}: View) {
  return context?.cached_until && context.tokens > large && (status === 'idle' || status === 'error') && Date.parse(context.cached_until) < Date.now()
    ? say('앞부분의 캐시가 식었을 수 있습니다. 다음 말에서 {n}토큰을 처음부터 읽습니다.', {n: context.tokens.toLocaleString()}) : ''
}

interface Shown {of: HeadPart; name: string}
function Parts({view, cold, close, show}: {view: View; cold: string; close: () => void; show: (part: Shown) => void}) {
  const {tokens, window, limit} = view.context!, url = conversationEndpoint(view.id)
  const read = useRead<Transcript>(url + '/context', tokens)
  const parts = read?.data && contextParts(read.data), worth = read?.data?.worth, reread = read?.data?.reread_usd
  const little = !!parts && parts.at(-1)!.tokens < worthwhile, idle = !parts || little || view.compacting
  const [keep, setKeep] = useState('')
  const goOn = (id: ActionId) => <button type="button" className="pick-row" disabled={!available().includes(id)} onClick={() => {close(); act(id)}}><Icon name={actions[id].icon!}/><span>{actions[id].name}</span></button>
  const opener = (of: HeadPart, name: string) => <button type="button" title={say('모델에게 간 글 보기')} onClick={() => {close(); show({of, name})}}>{name}</button>
  return <div className="ctxpop">
    <div className="big"><b>{compact(tokens)}</b><span>{say('{limit}에서 압축 · 창 {window}', {limit: compact(limit), window: compact(window)})}</span></div>
    {read?.error ? <div role="alert">{read.error}</div> : !parts ? <Loading/> : <>
      <div className="ctxbar" aria-hidden="true">{parts.map((p, i) => p.tokens > 0 && <i key={i} className={'part-' + i} style={{width: 100 * p.tokens / Math.max(limit, tokens) + '%'}}/>)}</div>
      <ul>{parts.map((p, i) => p.tokens > 0 && <Fragment key={i}><li><i className={'part-' + i}/>{p.parts.length === 1 ? opener(p.parts[0].of, p.name) : <span>{p.name}</span>}<span>{say('약')} {compact(p.tokens)}</span></li>
        {p.parts.length > 1 && p.parts.map(({of, tokens}) => <li className="sub" key={of.kind + of.name}>{opener(of, headName(of))}<span>{say('약')} {compact(tokens)}</span></li>)}</Fragment>)}</ul>
      {leftOut(read!.data!).map(line => <p key={line}>{line}</p>)}
      {cold && <p className="cold">{cold}{!!reread && <> <span className="priv">{say('약 {usd}', {usd: dollars(reread)})}</span></>}</p>}
      {!!worth && (!!worth.usd || !!uncostly(worth)) && <p><span className="priv">{say('이 대화 {usd}', {usd: dollars(worth.usd)})}</span>{uncostly(worth) && ' · ' + uncostly(worth)}</p>}</>}
    <hr/><form onSubmit={e => {e.preventDefault(); close(); void pack(view.id, keep)}}>
      <input value={keep} maxLength={2000} disabled={idle} placeholder={say('꼭 남길 것(비워도 됨)')} aria-label={say('압축할 때 꼭 남길 것')} onChange={e => setKeep(e.target.value)}/>
      <button className="pick-row" disabled={idle} title={little ? say('압축할 대화가 아직 적습니다') : undefined}><Icon name="fold"/><span>{actions.pack.name}</span></button></form>
    <hr/>{goOn('carry')}{goOn('fresh')}</div>
}

/** How full the model is, against the point where Theora compacts by itself. Pressed, it tells what fills it. */
export function ContextRing({view}: {view: View}) {
  const [open, setOpen] = useState(false), [shown, show] = useState<Shown>()
  useActions({pack: !!view.context && !view.compacting && (() => void pack(view.id))})
  // Nothing counts the time down. It is looked at again when the person comes to write.
  const [, lookAgain] = useReducer((n: number) => n + 1, 0)
  useEffect(() => {
    const came = (e: FocusEvent) => { if ((e.target as Element).matches('.edit')) lookAgain() }
    document.addEventListener('focusin', came)
    return () => document.removeEventListener('focusin', came)
  }, [])
  if (!view.context) return null
  const {tokens, limit} = view.context, full = Math.min(1, tokens / limit), round = 2 * Math.PI * 6.5
  const cold = coldWords(view), label = say('컨텍스트 {n} · {limit}에서 압축', {n: compact(tokens), limit: compact(limit)}) + (cold && '\n' + cold)
  return <>{shown && <PartText conversation={view.id} part={shown} close={() => show(undefined)}/>}<Popover label={say('컨텍스트')} placement="above" alignment="end" padding={0} hasCloseButton={false} isOpen={open} onOpenChange={setOpen} className="pick-pop"
    content={open && <Parts view={view} cold={cold} close={() => setOpen(false)} show={show}/>}>
    {trigger => <button type="button" className={'ctxring' + (full >= .8 ? ' full' : '') + (cold && ' cold')} aria-label={label} title={label} {...trigger}>
      <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.5"/><circle cx="8" cy="8" r="6.5" strokeDasharray={cold ? '2.1 3 '.repeat(Math.max(1, Math.round(round * full / 5.1))) + '0 ' + round : Math.max(.5, round * full) + ' ' + round}/></svg></button>}
  </Popover></>
}
