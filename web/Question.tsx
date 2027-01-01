import { useImperativeHandle, useLayoutEffect, useRef, useState, type Ref } from 'react'
import { flushSync } from 'react-dom'
import { conversationEndpoint, errorText, request } from './api'
import type { Answer, Pending, Question } from './conversation'
import { useCardKeys } from './actions'
import { AskCard, Num, type AskProps } from './AskCard'
import { Attachments, takesFiles } from './Attachments'
import { arrived, attachAll, type Arriving } from './attach'
import { timeOf } from './detail'
import type { CardPanelProps } from './Chat'
import { draftOf, type DraftFile } from './draft'
import { IconButton } from './icons'
import { withSecrets } from './Secret'
import { DraftArea } from './DraftArea'
import { say } from './text'

/** The answer to one question so far. Words and files of the person's own stay when an option is picked instead. */
interface Reply { picks: string[]; text: string; files: DraftFile[]; arriving: Arriving[]; own: boolean }
const none: Reply = {picks: [], text: '', files: [], arriving: [], own: false}
const valuesOf = ({picks, text, own}: Reply) => [...new Set(own && text.trim() ? [...picks, text.trim()] : picks)]
const filesOf = ({files, own}: Reply) => own ? files : []
const answered = (reply: Reply) => valuesOf(reply).length + filesOf(reply).length > 0

type TakeKey = (key: string) => boolean

function Choices({id, q, reply, change, attach, link, next, other, folded, keys, setCard, openCard}: CardPanelProps & {
  id: string; q: Question; reply: Reply; next: () => void
  /** Picking the one answer goes on to the next question, unless it is to stay. */
  change: (edit: (reply: Reply) => Reply, go?: boolean) => void
  attach: (files: File[]) => void; link: (file: DraftFile) => string
  /** Goes to the question after this one, around to the first. */
  other: () => boolean; folded: boolean; keys: Ref<TakeKey>
}) {
  const clickedHere = useRef(false)
  const own = useRef<HTMLTextAreaElement>(null), chooser = useRef<HTMLInputElement>(null)
  const [pointed, setPointed] = useState<string>()
  const {picks, text, files, arriving} = reply
  const previews = q.options.filter(o => o.preview)
  const active = previews.find(o => o.label === pointed) ?? previews.find(o => picks.includes(o.label)) ?? previews[0]
  useLayoutEffect(() => {
    setCard(active && {id, title:active.label, body:<pre key={active.label} className="choice-preview">{active.preview}</pre>})
    return () => setCard(undefined)
  }, [id, active, setCard])
  function choose(label: string, stay = false) {
    if (!q.multiSelect) change(reply => ({...reply, picks: [label], own: false}), !stay)
    else change(reply => ({...reply, picks: reply.picks.includes(label) ? reply.picks.filter(p => p !== label) : [...reply.picks, label]}))
  }
  // A number only picks, and the one after the last goes to an answer of one's own.
  useImperativeHandle(keys, () => key => {
    if (folded) return false
    if (key === 'Tab') return other()
    const option = q.options[Number(key)-1]
    if (option) {setPointed(option.label); choose(option.label, true)}
    else if (Number(key) === q.options.length+1) own.current?.focus()
    else if (key === 'Enter' && answered(reply)) next()
    else return false
    return true
  })
  // An answer of one's own takes the place of the one option. Emptied, it only takes itself back.
  function write(part: Partial<Reply>) {
    change(reply => {
      const now = {...reply, ...part}, filled = !!now.text.trim() || now.files.length > 0
      return {...now, own: filled, picks: filled && !q.multiSelect ? [] : reply.picks}
    })
  }
  function row(option: Question['options'][number], i: number) {
    const label = option.label, checked = picks.includes(label)
    const point = option.preview ? () => setPointed(label) : undefined
    return <div key={label} className={'question-row' + (checked ? ' selected' : '')}
      onMouseEnter={point} onFocus={point}>
      <button className="question-choice" aria-pressed={checked} onClick={event => {
        // A double click's second click lands on the next question drawn in the same place.
        if (event.detail > 1 && (!q.multiSelect || !clickedHere.current)) return
        clickedHere.current = true
        choose(label)
      }}>
        <Num n={i+1}/><b title={label}>{label}</b>
        <small>{option.description}</small>
      </button>
      {option.preview && <IconButton name="eye" label={say('{label} 미리보기', {label})} onClick={() => {setPointed(label); openCard(id)}}/>}
    </div>
  }
  return <div className="question-block">
    <div className="question-header">{q.header}</div><p>{q.question}</p>
    <div role="group" aria-label={q.question}>
      {q.options.map(row)}
      <div className={'question-row own' + (reply.own ? ' selected' : '')} {...takesFiles(attach)}>
        <label className="question-choice">{q.options.length > 0 && <Num n={q.options.length+1}/>}
          <DraftArea ref={own} rows={1} placeholder={say('직접 쓰기')} aria-label={say('직접 쓰기')} value={text} onChange={e => write({text: e.target.value})}
            onFocus={() => {if (!reply.own) write({})}} onPaste={e => {if (e.clipboardData.files.length) {e.preventDefault(); attach([...e.clipboardData.files])}}}
            onKeyDown={e => {if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode !== 229) {e.preventDefault(); if (reply.own) next()}}}/>
        </label>
        <input type="file" hidden multiple ref={chooser} onChange={e => {attach(Array.from(e.target.files || [])); e.target.value = ''}}/>
        <IconButton name="clip" label={say('답에 파일 붙이기')} title={say('답에 파일 붙이기 · 이미지, PDF, 텍스트')} onClick={() => chooser.current?.click()}/>
        <Attachments files={files} arriving={arriving} link={link} remove={file => write({files: files.filter(f => f !== file)})}/>
      </div>
    </div>
  </div>
}

export function QuestionCard({p, conversation, refresh, setCard, openCard, folded, fold, back}: AskProps) {
  const questions = p.questions!, url = conversationEndpoint(conversation) + '/asks/' + encodeURIComponent(p.id)
  const [step, setStep] = useState(0)
  const fieldset = useRef<HTMLFieldSetElement>(null)
  // The card takes the keys, not the question in it: the next question is no new card to the person's hands.
  const keys = useRef<TakeKey>(null)
  useCardKeys(key => keys.current!(key))
  const current = questions[step]
  const last = step === questions.length - 1
  const [replies, setReplies] = useState(new Map<string,Reply>())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const replyTo = (q: Question) => replies.get(q.question) || none
  const missing = questions.findIndex(q => !answered(replyTo(q))), attaching = questions.some(q => replyTo(q).arriving.length > 0)
  const change = ({question}: Question, edit: (reply: Reply) => Reply) => setReplies(prev => new Map(prev).set(question, edit(prev.get(question) || none)))
  function goTo(next: number) {
    const inside = fieldset.current!.contains(document.activeElement)
    flushSync(() => setStep(next))
    if (inside) fieldset.current?.focus()
  }
  // The files belong to the question they were given to, also when another is shown by the time they are up.
  function attach(q: Question, files: File[]) {
    if (!files.length) return
    const post = (file: File, signal: AbortSignal) => request<DraftFile>(url + '/files?name=' + encodeURIComponent(file.name), file, signal)
    attachAll(files, post, edit => change(q, reply => {
      const {files, arriving} = arrived(edit(reply.arriving))
      return {...reply, arriving, ...files.length && {files: [...reply.files, ...files], own: true, picks: q.multiSelect ? reply.picks : []}}
    }), setError)
  }
  async function send() {
    if (attaching) return
    setBusy(true)
    setError('')
    const files = questions.flatMap(q => filesOf(replyTo(q)).length ? [[q.question, filesOf(replyTo(q))]] : [])
    try {
      await request(url, {decision:'answer', answers:Object.fromEntries(questions.map(q => [q.question, valuesOf(replyTo(q))])), ...files.length && {files:Object.fromEntries(files)}})
      refresh()
      back()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  // The last answer sends them all, or goes back to the question left out.
  const next = () => !last ? goTo(step+1) : missing < 0 ? void send() : goTo(missing)
  return <AskCard p={p} className="question-card" folded={folded} fold={fold} title={p.summary} note={questions.length > 1 ? step+1+'/'+questions.length : ''} line={current.question}>
    <fieldset ref={fieldset} tabIndex={-1} disabled={busy}>
      <Choices key={current.question} id={p.id} setCard={setCard} openCard={openCard} q={current} reply={replyTo(current)} folded={folded || busy} keys={keys}
        attach={files => attach(current, files)} link={draftOf(conversation).link}
        next={next} other={() => {if (questions.length > 1) goTo((step+1) % questions.length); return questions.length > 1}} change={(edit, go) => {
          change(current, edit)
          if (go && !last) goTo(step+1)
        }}/>
      <div className="card-acts end">
        {step > 0 && <button className="btn" onClick={() => goTo(step-1)}>{say('이전')}</button>}
        {last ? <button className="btn" disabled={missing >= 0 || attaching} onClick={send}>{say('보내기')}</button>
          : <button className="btn" disabled={!answered(replyTo(current))} onClick={() => goTo(step+1)}>{say('다음')}</button>}
      </div>
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </AskCard>
}

export function QuestionLine({questions, answer, at}: {questions?: Question[]; answer?: Answer; at: string}) {
  const items = questions ?? Object.keys(answer?.answers ?? {}).map(question => ({header: question, question}))
  const rows = items.map(({header, question}) => ({header, question, values: [...(answer?.answers?.[question] ?? []), ...(answer?.file_names?.[question] ?? [])]}))
  const result = answer?.decision === 'answer' ? '' : answer?.decision === 'words' ? say('말로 답함') : answer ? say('취소됨') : say('답 없이 끝남')
  // The answered card shrinks to the rows the person picked, so the pick reads as their decision, not as a muted log line.
  return <section className={'card question-line' + (result ? '' : ' answered')}>
    <time dateTime={at}>{timeOf(at)}</time>
    {rows.map(r => <div key={r.question} className="question-answer">
      <div className="question-ask">{r.header === r.question ? r.question : r.header+' · '+r.question}</div>
      {r.values.map(v => <div key={v} className="question-pick"><span aria-hidden="true">✓</span><b>{withSecrets(v)}</b></div>)}
      {!r.values.length && result && <div className="question-pick none">{result}</div>}
    </div>)}
  </section>
}
