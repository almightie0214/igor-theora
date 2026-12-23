import { useLayoutEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { conversationEndpoint, errorText, request } from './api'
import type { Answer, Pending, Question } from './conversation'
import { useCardKeys } from './actions'
import { AskCard, Num, type AskProps } from './AskCard'
import { timeOf } from './detail'
import type { CardPanelProps } from './Chat'
import { IconButton } from './icons'
import { say } from './text'

function Choices({id, q, values, change, next, other, folded, setCard, openCard}: CardPanelProps & {
  id: string; q: Question; values: string[]; next: () => void
  /** Picking the one answer goes on to the next question, unless it is to stay. */
  change: (values: string[], stay?: boolean) => void
  /** Goes to the question after this one, around to the first. */
  other: () => boolean; folded: boolean
}) {
  const clickedHere = useRef(false)
  const own = useRef<HTMLTextAreaElement>(null)
  const [pointed, setPointed] = useState<string>()
  const [text, setText] = useState(() => values.find(v => !q.options.some(o => o.label === v)) ?? '')
  const written = text.trim()
  const previews = q.options.filter(o => o.preview)
  const active = previews.find(o => o.label === pointed) ?? previews.find(o => values.includes(o.label)) ?? previews[0]
  useLayoutEffect(() => {
    setCard(active && {id, title:active.label, body:<pre key={active.label} className="choice-preview">{active.preview}</pre>})
    return () => setCard(undefined)
  }, [id, active, setCard])
  function choose(value: string, stay = false) {
    if (!q.multiSelect) change([value], stay)
    else change(values.includes(value) ? values.filter(v => v !== value) : [...values, value])
  }
  // A number only picks, and the one after the last goes to an answer of one's own.
  useCardKeys(id, key => {
    if (folded) return false
    if (key === 'Tab') return other()
    const option = q.options[Number(key)-1]
    if (option) {setPointed(option.label); choose(option.label, true)}
    else if (Number(key) === q.options.length+1) own.current?.focus()
    else if (key === 'Enter' && values.length) next()
    else return false
    return true
  })
  function write(next: string) {
    setText(next)
    const value = next.trim()
    // An emptied answer only takes itself back; it leaves a chosen option alone.
    const keep = q.multiSelect || !value ? values.filter(v => v !== written && v !== value) : []
    change(value ? [...keep, value] : keep, true)
  }
  function row(option: Question['options'][number], i: number) {
    const label = option.label, checked = values.includes(label)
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
  const chosen = !!written && values.includes(written)
  return <div className="question-block">
    <div className="question-header">{q.header}</div><p>{q.question}</p>
    <div role="group" aria-label={q.question}>
      {q.options.map(row)}
      <div className={'question-row' + (chosen ? ' selected' : '')}>
        <label className="question-choice"><Num n={q.options.length+1}/>
          <textarea ref={own} rows={1} placeholder={say('직접 쓰기')} aria-label={say('직접 쓰기')} value={text} onChange={e => write(e.target.value)}
            onFocus={() => {if (written && !chosen) write(text)}}
            onKeyDown={e => {if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode !== 229) {e.preventDefault(); if (chosen) next()}}}/>
        </label>
      </div>
    </div>
  </div>
}

export function QuestionCard({p, conversation, refresh, setCard, openCard, folded, fold, back}: AskProps) {
  const questions = p.questions!
  const [step, setStep] = useState(0)
  const fieldset = useRef<HTMLFieldSetElement>(null)
  const current = questions[step]
  const last = step === questions.length - 1
  const [answers, setAnswers] = useState(new Map<string,string[]>())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const missing = questions.findIndex(q => !answers.get(q.question)?.length)
  function goTo(next: number) {
    const inside = fieldset.current!.contains(document.activeElement)
    flushSync(() => setStep(next))
    if (inside) fieldset.current?.focus()
  }
  async function send() {
    setBusy(true)
    setError('')
    try {
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision:'answer', answers:Object.fromEntries(answers)})
      refresh()
      back()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  // The last answer sends them all, or goes back to the question left out.
  const next = () => !last ? goTo(step+1) : missing < 0 ? void send() : goTo(missing)
  return <AskCard p={p} className="question-card" folded={folded} fold={fold} title={p.summary} note={questions.length > 1 ? step+1+'/'+questions.length : ''} line={current.question}>
    <fieldset ref={fieldset} tabIndex={-1} disabled={busy}>
      <Choices key={current.question} id={p.id} setCard={setCard} openCard={openCard} q={current} values={answers.get(current.question) || []} folded={folded || busy}
        next={next} other={() => {if (questions.length > 1) goTo((step+1) % questions.length); return questions.length > 1}} change={(values, stay) => {
          setAnswers(prev => new Map(prev).set(current.question, values))
          if (!stay && !current.multiSelect && values.length && !last) goTo(step+1)
        }}/>
      <div className="card-acts end">
        {step > 0 && <button className="btn" onClick={() => goTo(step-1)}>{say('이전')}</button>}
        {last ? <button className="btn" disabled={missing >= 0} onClick={send}>{say('보내기')}</button>
          : <button className="btn" disabled={!answers.get(current.question)?.length} onClick={() => goTo(step+1)}>{say('다음')}</button>}
      </div>
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </AskCard>
}

export function QuestionLine({questions, answer, at}: {questions?: Question[]; answer?: Answer; at: string}) {
  const rows = questions?.map(q => ({header:q.header, question:q.question, values:answer?.answers?.[q.question] || []}))
    ?? Object.entries(answer?.answers || {}).map(([question, values]) => ({header:question, question, values}))
  const result = answer?.decision === 'answer' ? '' : answer?.decision === 'words' ? say('말로 답함') : answer ? say('취소됨') : say('답 없이 끝남')
  // The answered card shrinks to the rows the person picked, so the pick reads as their decision, not as a muted log line.
  return <section className={'card question-line' + (result ? '' : ' answered')}>
    <time dateTime={at}>{timeOf(at)}</time>
    {rows.map(r => <div key={r.question} className="question-answer">
      <div className="question-ask">{r.header === r.question ? r.question : r.header+' · '+r.question}</div>
      {r.values.map(v => <div key={v} className="question-pick"><span aria-hidden="true">✓</span><b>{v}</b></div>)}
      {!r.values.length && result && <div className="question-pick none">{result}</div>}
    </div>)}
  </section>
}
