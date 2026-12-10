import { useLayoutEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { conversationEndpoint, errorText, request } from './api'
import type { Answer, Pending, Question } from './conversation'
import { timeOf } from './detail'
import type { CardPanelProps } from './Chat'
import { IconButton } from './icons'
import { Modal } from './Modal'

function Choices({id, q, values, change, setCard, openCard}: CardPanelProps & {id: string; q: Question; values: string[]; change: (values: string[]) => void}) {
  const clickedHere = useRef(false)
  const [pointed, setPointed] = useState<string>()
  const [draft, setDraft] = useState<string>()
  const other = values.find(v => !q.options.some(o => o.label === v))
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
  function save() {
    const value = draft?.trim()
    const keep = q.multiSelect ? values.filter(v => v !== other && v !== value) : []
    change(value ? [...keep, value] : keep)
    setDraft(undefined)
  }
  function row(label: string, checked: boolean, action: () => void, option?: Question['options'][number]) {
    const point = option?.preview ? () => setPointed(label) : undefined
    return <div key={option?.label ?? ''} className={'question-row' + (checked ? ' selected' : '')}
      onMouseEnter={point} onFocus={point}>
      <button className="question-choice" aria-pressed={checked} onClick={event => {
        // A double click's second click lands on the next question drawn in the same place.
        if (event.detail > 1 && (!q.multiSelect || !clickedHere.current)) return
        clickedHere.current = true
        action()
      }}>
        <span aria-hidden="true">{checked && '✓'}</span><b title={label}>{label}</b>
        {option && <small>{option.description}</small>}
      </button>
      {option?.preview && <IconButton name="eye" label={label+' 미리보기'} onClick={() => {setPointed(label); openCard(id)}}/>}
    </div>
  }
  return <div className="question-block">
    <div className="question-header">{q.header}</div><p>{q.question}</p>
    <div role="group" aria-label={q.question}>
      {q.options.map(o => row(o.label, values.includes(o.label), () => choose(o.label), o))}
      {row(other || '직접 쓰기', !!other, () => setDraft(other || ''))}
    </div>
    {draft !== undefined && <Modal title="직접 쓰기" close={() => setDraft(undefined)}>
      <textarea className="question-write" aria-label={q.question} autoFocus value={draft} onChange={e => setDraft(e.target.value)}/>
      <div className="question-actions"><button className="btn" disabled={!draft.trim() && !other} onClick={save}>확인</button></div>
    </Modal>}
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
      <Choices key={current.question} id={p.id} setCard={setCard} openCard={openCard} q={current} values={answers.get(current.question) || []} change={values => {
        setAnswers(prev => new Map(prev).set(current.question, values))
        if (!current.multiSelect && values.length && !last) goTo(step+1)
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
  const rows = questions?.map(q => ({header:q.header, question:q.question, values:answer?.answers?.[q.question]}))
    ?? Object.entries(answer?.answers || {}).map(([question, values]) => ({header:question, question, values}))
  const result = answer?.decision === 'answer' ? '' : answer?.decision === 'words' ? '말로 답함' : answer ? '취소됨' : '답 없이 끝남'
  const summary = rows.map(r => [r.header,r.values?.join(', ')].filter(Boolean).join(' '))
  return <details className="question-line"><summary>{[...summary, result, timeOf(at)].filter(Boolean).join(' · ')}</summary>
    {rows.map(r => <div key={r.question}>{r.question} — {r.values?.join(', ') || result}</div>)}
  </details>
}
