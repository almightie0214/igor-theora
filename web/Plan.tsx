import { useContext, useMemo, useState, useSyncExternalStore } from 'react'
import { useCardKeys } from './actions'
import { conversationEndpoint, conversationPath, errorText, panelPath, request } from './api'
import { AskCard, type AskProps } from './AskCard'
import { CommentBubble, commentKey, type AddComment } from './Code'
import { leaveIcons, modes, type Answer, type Item, type Mode, type View } from './conversation'
import { timeOf } from './detail'
import { downloadText } from './download'
import { draftOf } from './draft'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { read as partsOf } from './marks'
import { Leads } from './open'
import { openUnder } from './PointMenu'
import { SaveFile } from './SaveFile'
import { Patch } from './Steps'
import { say } from './text'
import { copyAndSay } from './Toast'
import { useRead } from './useRead'
import './plan.css'

/** Where the plan that waits for an answer can be read. */
export function waitingPlan(view?: View) {
  const p = view?.pending
  const row = p?.kind === 'plan' && view!.items.findLast(it => it.kind === 'plan' && it.data?.id === p.id)
  return row ? panelPath(view!.id, 'plan', {id: row.id}) : ''
}

/** What a plan begins in. */
const startNames: Record<Mode, string> = {default: say('묻기로 시작'), auto: say('자동으로 시작'), full: say('전체 권한으로 시작')}

/** A plan that waits for the person. They let it begin, here or in a new conversation; what they write in the message box has it written again. */
export function PlanCard({p, view, refresh, folded, fold, back, navigate}: Pick<AskProps, 'p' | 'refresh' | 'folded' | 'fold' | 'back'> & {view: View; navigate: (path: string) => void}) {
  const draft = draftOf(view.id), notes = useSyncExternalStore(draft.subscribe, draft.comments).filter(c => c.plan && !c.sent)
  const url = conversationEndpoint(view.id) + '/asks/' + encodeURIComponent(p.id), address = waitingPlan(view)
  const [busy, setBusy] = useState(false), [error, setError] = useState('')
  async function begin(where: () => Promise<unknown>) {
    setBusy(true); setError('')
    try {
      await where()
      draft.change({comments: draft.comments().filter(c => !notes.includes(c))})
    } catch (e) { setError(errorText(e)); setBusy(false) }
  }
  const approve = (mode: Mode) => begin(async () => {
    await request(url, {decision: 'approve', mode, comments: notes})
    refresh()
    back()
  })
  const elsewhere = () => begin(async () => navigate(conversationPath((await request<{id: string}>(url + '/elsewhere', {comments: notes})).id)))
  useCardKeys(key => {
    if (folded || busy || key !== 'Enter') return false
    void approve(view.mode)
    return true
  })
  return <AskCard p={p} className="plan-card" folded={folded} fold={fold} title={say('계획') + ' · ' + p.name}>
    <fieldset className="card-acts" disabled={busy}>
      <span className="nbtn"><button type="button" className="btn" onClick={() => void approve(view.mode)}><kbd className="num" aria-hidden="true">Enter</kbd>
        {notes.length ? say('댓글 {n}개와 함께 승인', {n: notes.length}) : say('승인') + ' · ' + startNames[view.mode]}</button>
      <button type="button" className="btn" aria-haspopup="menu" aria-label={say('승인한 뒤의 권한 모드')} title={say('승인한 뒤의 권한 모드')} onClick={e => openUnder(e.currentTarget, say('승인한 뒤의 권한 모드'),
        [(Object.keys(modes) as Mode[]).map(mode => ({name: say('승인') + ' · ' + startNames[mode], icon: leaveIcons[mode], chosen: mode === view.mode, run: () => approve(mode)}))])}><Icon name="down"/></button></span>
      <button type="button" className="btn" onClick={() => void elsewhere()}>{say('새 대화에서 시작')}</button>
      {address && <button type="button" className="btn" onClick={() => navigate(address)}>{say('문서 열기')}</button>}
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </AskCard>
}

/** What came of a plan. */
export const planEnds: Record<string, string> = {approve: say('승인함'), elsewhere: say('새 대화에서 시작함'), words: say('고쳐 달라고 함'), canceled: say('답하기 전에 멈춤')}

/** A plan where the assistant offered it. */
export function PlanLine({item, conversation, answer, go}: {item: Item; conversation: string; answer?: Answer; go: (path: string) => void}) {
  const end = answer && planEnds[answer.decision], to = answer?.conversation
  return <div className="flow planline"><Icon name="plan"/><button type="button" className="what" onClick={() => go(panelPath(conversation, 'plan', {id: item.id}))}>
      <span>{say('계획')}</span><b>{item.text}</b>{item.version! > 1 && <span className="dim">{say('버전 {n}', {n: item.version!})}</span>}</button>
    {to ? <button type="button" className="what dim" onClick={() => go(conversationPath(to))}>{end}</button> : end && <span className="dim">{end}</span>}</div>
}

interface PlanText { title: string; body: string; versions: {id: number; at: string; version: number}[] }

/** A plan as a document: its versions, what changed from one to the next, and comments on its parts. */
export function PlanView({conversation, event, choose, commented, add}: {
  conversation: string; event: number
  /** Goes to another version. */
  choose: (event: number) => void
  commented: Set<string>; add: AddComment
}) {
  const {files} = useContext(Leads), about = (quote: string) => ({path: '', line: 0, range: '', quote, plan: event})
  const path = conversationEndpoint(conversation) + '/plans/' + event, read = useRead<PlanText>(path, 0)
  const [compared, setCompared] = useState(0), [saving, setSaving] = useState(false)
  const plan = read?.data
  if (!plan) return read?.error ? <div className="pbody"><div role="alert" className="interp">{read.error}</div></div> : <Loading/>
  const {title, body, versions} = plan, at = versions.find(v => v.id === event)!, comparing = compared === event
  const file = title.replace(/[\\/:*?"<>|]/g, ' ').trim() + '.md'
  return <>
    <div className="fbar planbar">
      <button type="button" className="btn" aria-haspopup="menu" disabled={versions.length < 2} onClick={e => openUnder(e.currentTarget, say('버전 고르기'), [versions.toReversed().map(v =>
        ({name: say('버전 {n}', {n: v.version}), side: timeOf(v.at), chosen: v === at, run: () => choose(v.id)}))])}>{say('버전 {n} / {all}', {n: at.version, all: versions.length})}{versions.length > 1 && <Icon name="down"/>}</button>
      {at.version > 1 && <button type="button" className="btn" aria-pressed={comparing} onClick={() => setCompared(comparing ? 0 : event)}>{say('앞 버전과 견주기')}</button>}
      <span className="gap"/>
      <IconButton name="more" label={say('계획 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('계획 메뉴'), [[{name: say('복사'), icon: 'copy', run: () => copyAndSay(body)},
        {name: say('받기'), icon: 'dl', run: () => downloadText(file, body, 'text/markdown')}, ...files ? [{name: say('프로젝트에 저장…'), icon: 'save' as const, run: () => setSaving(true)}] : []]])}/></div>
    {comparing ? <Compared path={path + '/change'}/> : <div className="pbody"><Parts body={body} commented={quote => commented.has(commentKey(about(quote)))} add={(quote, text) => add({...about(quote), text})}/></div>}
    {saving && files && <SaveFile text={body} name={'docs/plans/' + file} files={files} close={() => setSaving(false)}/>}
  </>
}

function Compared({path}: {path: string}) {
  const read = useRead<{patch?: string; truncated?: boolean}>(path, 0)
  if (!read?.data) return read?.error ? <div className="pbody"><div role="alert" className="interp">{read.error}</div></div> : <Loading/>
  return <div className="pbody flush">{read.data.patch ? <Patch path="plan.md" patch={read.data.patch} truncated={read.data.truncated}/> : <div className="dim fnote">{say('바뀐 것 없음')}</div>}</div>
}

function Parts({body, commented, add}: {body: string; commented: (quote: string) => boolean; add: (quote: string, text: string) => void}) {
  const [writing, write] = useState<number>()
  const parts = useMemo(() => {
    const all = partsOf(body), named = all.filter(part => part.type === 'def').map(part => part.raw).join('\n')
    return all.filter(part => part.type !== 'space' && part.type !== 'def').map(part => ({type: part.type, quote: part.raw.trim(), text: part.raw + (named && '\n\n' + named)}))
  }, [body])
  return <div className="plan-parts">{parts.map(({type, quote, text}, i) => <div key={i} className={commented(quote) ? 'plan-part has' : 'plan-part'}>
    <Markdown text={text}/>{type !== 'heading' && type !== 'hr' && <IconButton name="comment" label={say('댓글')} onClick={() => write(writing === i ? undefined : i)}/>}
    {writing === i && <CommentBubble className="under-part" label={say('계획에 댓글')} close={() => write(undefined)} save={text => { write(undefined); add(quote, text) }}/>}</div>)}</div>
}
