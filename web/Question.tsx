import { useLayoutEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { conversationEndpoint, errorText, request } from './api'
import type { Answer, Pending, Question } from './conversation'
import { timeOf } from './detail'
import type { CardPanelProps } from './Chat'
import { IconButton } from './icons'

function Choices({id, q, values, change, next, setCard, openCard}: CardPanelProps & {
  id: string; q: Question; values: string[]; change: (values: string[], typing?: boolean) => void; next: () => void
}) {
  const clickedHere = useRef(false)
  const [pointed, setPointed] = useState<string>()
  const [text, setText] = useState(() => values.find(v => !q.options.some(o => o.label === v)) ?? '')
  const written = text.trim()
  const previews = q.options.filter(o => o.preview)
  const active = previews.find(o => o.label === pointed) ?? previews.find(o => values.includes(o.label)) ?? previews[0]
  useLayoutEffect(() => {
    setCard(active && {id, title:active.label, body:<pre key={active.label} className="choice-preview">{active.preview}</pre>})
    return () => setCard(undefined)
  }, [id, active, setCard])
  function choose(value: string) {
    if (!q.multiSelect) change([value])
    else change(values.includes(value) ? values.filter(v => v !== value) : [...values, value])
  }
  function write(next: string) {
    setText(next)
    const value = next.trim()
    // An emptied answer only takes itself back; it leaves a chosen option alone.
    const keep = q.multiSelect || !value ? values.filter(v => v !== written && v !== value) : []
    change(value ? [...keep, value] : keep, true)
  }
  function row(option: Question['options'][number]) {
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
        <span aria-hidden="true">{checked && '✓'}</span><b title={label}>{label}</b>
        <small>{option.description}</small>
      </button>
      {option.preview && <IconButton name="eye" label={label+' 미리보기'} onClick={() => {setPointed(label); openCard(id)}}/>}
    </div>
  }
  const chosen = !!written && values.includes(written)
  return <div className="question-block">
    <div className="question-header">{q.header}</div><p>{q.question}</p>
    <div role="group" aria-label={q.question}>
      {q.options.map(row)}
      <div className={'question-row' + (chosen ? ' selected' : '')}>
        <label className="question-choice"><span aria-hidden="true">{chosen && '✓'}</span>
          <textarea rows={1} placeholder="직접 쓰기" aria-label="직접 쓰기" value={text} onChange={e => write(e.target.value)}
            onFocus={() => {if (written && !chosen) write(text)}}
            onKeyDown={e => {if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode !== 229) {e.preventDefault(); if (chosen) next()}}}/>
        </label>
      </div>
    </div>
  </div>
}

export function QuestionCard({p, conversation, refresh, setCard, openCard}: CardPanelProps & {p: Pending; conversation: string; refresh: () => void}) {
  const questions = p.questions!
  const [step, setStep] = useState(0)
  const fieldset = useRef<HTMLFieldSetElement>(null)
  const current = questions[step]
  const last = step === questions.length - 1
  const [answers, setAnswers] = useState(new Map<string,string[]>())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  function goTo(next: number) {
    flushSync(() => setStep(next))
    fieldset.current?.focus()
  }
  async function send() {
    setBusy(true)
    setError('')
    try {
      await request(conversationEndpoint(conversation)+'/asks/'+encodeURIComponent(p.id), {decision:'answer', answers:Object.fromEntries(answers)})
      refresh()
    } catch (err) { setError(errorText(err)); setBusy(false) }
  }
  return <section className="card question-card" aria-labelledby={'ask-'+p.id}>
    <h3 id={'ask-'+p.id}><i className="dot warn"/> {p.summary} {questions.length > 1 && <span className="dim">{step+1}/{questions.length}</span>}</h3>
    <fieldset ref={fieldset} tabIndex={-1} disabled={busy}>
      <Choices key={current.question} id={p.id} setCard={setCard} openCard={openCard} q={current} values={answers.get(current.question) || []}
        next={() => {if (!last) goTo(step+1)}} change={(values, typing) => {
          setAnswers(prev => new Map(prev).set(current.question, values))
          if (!typing && !current.multiSelect && values.length && !last) goTo(step+1)
        }}/>
      <div className="question-actions">
        {step > 0 && <button className="btn" onClick={() => goTo(step-1)}>이전</button>}
        {last ? <button className="btn" disabled={questions.some(q => !answers.get(q.question)?.length)} onClick={send}>보내기</button>
          : <button className="btn" disabled={!answers.get(current.question)?.length} onClick={() => goTo(step+1)}>다음</button>}
      </div>
    </fieldset>
    {error && <div role="alert">{error}</div>}
  </section>
}

export function QuestionLine({questions, answer, at}: {questions?: Question[]; answer?: Answer; at: string}) {
  const rows = questions?.map(q => ({header:q.header, question:q.question, options:q.options.map(o => o.label), values:answer?.answers?.[q.question] || []}))
    ?? Object.entries(answer?.answers || {}).map(([question, values]) => ({header:question, question, options:[], values}))
  const result = answer?.decision === 'answer' ? '' : answer?.decision === 'words' ? '말로 답함' : answer ? '취소됨' : '답 없이 끝남'
  // The answered card shrinks to the rows the person picked, so the pick reads as their decision, not as a muted log line.
  return <section className={'card question-line' + (result ? '' : ' answered')}>
    <time dateTime={at}>{timeOf(at)}</time>
    {rows.map(r => {
      const rest = r.options.filter(o => !r.values.includes(o))
      return <div key={r.question} className="question-answer">
        <div className="question-ask">{r.header === r.question ? r.question : r.header+' · '+r.question}</div>
        {r.values.map(v => <div key={v} className="question-pick"><span aria-hidden="true">✓</span><b>{v}</b></div>)}
        {!r.values.length && result && <div className="question-pick none">{result}</div>}
        {!!r.values.length && !!rest.length && <div className="question-rest">고르지 않음: {rest.join(' · ')}</div>}
      </div>
    })}
  </section>
}
