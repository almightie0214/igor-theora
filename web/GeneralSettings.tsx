import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { keyName } from './actions'
import { LiveMarkdown } from './Markdown'
import { usePreferences, workLevels, type Preferences } from './preferences'
import './settings.css'
import { DesktopSettings } from './DesktopSettings'
import { ConfirmAction } from './Modal'
import { language, say } from './text'

/** The screen, the conversations, and what is put away or deleted by itself. */
export function GeneralSettings() {
  const preferences = usePreferences()
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('화면')}</h2></div>
      {preferences.error && <p role="alert" className="banner err">{preferences.error}</p>}
      <div className="s-row">{say('화면 모드')}<div className="s-seg s-end" role="group" aria-label={say('화면 모드')}>
        {(['light', 'dark', 'system'] as const).map((value, i) => <button key={value} aria-pressed={preferences.theme === value}
          onClick={() => preferences.save({theme: value})}>{[say('라이트'), say('다크'), say('시스템')][i]}</button>)}</div></div>
      {!!preferences.languages.length && <div className="s-row">{say('언어')}<div className="s-seg s-end" role="group" aria-label={say('언어')}>
        {preferences.languages.map(l => <button key={l.id} aria-pressed={language === l.id} onClick={() => preferences.save({language: l.id})}>{l.name}</button>)}</div></div>}
    </section>
    <ChatSettings/>
    <DesktopSettings/>
    <Cleanup/>
  </>
}

function Cleanup() {
  return <section className="s-group"><div className="s-head"><h2>{say('정리와 전원')}</h2></div>
    <Choice name={say('열지 않은 대화 보관')} of="archive_after" choices={[[0, say('안 함')], ...([7, 14, 30] as const).map(n => [n, say('{n}일', {n})] as [typeof n, string])]}/>
    <DeleteAfter/>
    <Choice name={say('작업 중 PC가 잠들지 않게')} of="awake" choices={[['power', say('전원 연결 때만')], ['always', say('늘')], ['never', say('안 함')]]}/>
  </section>
}

/** Archives that are older than what the person picks go at once, so these are counted and asked for first. */
function DeleteAfter() {
  const {delete_after: days, save} = usePreferences()
  const [old, setOld] = useState<{days: Preferences['delete_after']; count: number}>()
  const [error, setError] = useState('')
  async function choose(next: Preferences['delete_after']) {
    setError('')
    try {
      const count = next && (await request<{archived_at: string}[]>('/api/archives')).filter(i => Date.now() - Date.parse(i.archived_at) >= next * 864e5).length
      if (count) setOld({days: next, count})
      else void save({delete_after: next})
    } catch (e) { setError(errorText(e)) }
  }
  return <><div className="s-row">{say('보관본 지우기')}<div className="s-seg s-end" role="group" aria-label={say('보관본 지우기')}>
    {([[0, say('안 함')], [30, say('{n}일', {n: 30})], [90, say('{n}일', {n: 90})], [365, say('1년')]] as const).map(([value, label]) =>
      <button key={value} aria-pressed={days === value} onClick={() => void choose(value)}>{label}</button>)}</div></div>
    {error && <p role="alert">{error}</p>}
    {old && <ConfirmAction title={say('보관본 {n}개를 지울까요?', {n: old.count})} action="delete" label={say('지우고 저장')} close={() => setOld(undefined)}
      description={<p>{say('{n}일이 지난 보관본 {c}개가 지금 지워집니다. 되돌릴 수 없습니다.', {n: old.days, c: old.count})}</p>} confirm={() => void save({delete_after: old.days})}/>}
  </>
}

const sample = say('이렇게 **나타납니다**. 문장이 끝날 때까지 `기호`가 번쩍이지 않습니다.') + '\n\n' + say('다음 문단은 이어서 나옵니다.')
/** Writes a short answer the way the choices above make it. */
function AnswerPreview() {
  const [text, setText] = useState('')
  useEffect(() => setText(sample), [])
  return <div className="answer-preview" aria-hidden="true"><LiveMarkdown text={text}/></div>
}

function Choice<K extends 'send' | 'after_answer' | 'work' | 'think' | 'reveal' | 'archive_after' | 'awake'>({name, of, choices}: {name: string; of: K; choices: [Preferences[K], string][]}) {
  const preferences = usePreferences()
  return <div className="s-row">{name}<div className="s-seg s-end" role="group" aria-label={name}>{choices.map(([value, label]) =>
    <button key={value} aria-pressed={preferences[of] === value} onClick={() => preferences.save({[of]: value})}>{label}</button>)}</div></div>
}

function ChatSettings() {
  const {reveal, smooth, wrap, save} = usePreferences()
  const check = (name: string, on: boolean, change: (on: boolean) => void) => <label className="s-row"><span>{name}</span>
    <input className="s-end" type="checkbox" checked={on} onChange={e => change(e.target.checked)}/></label>
  return <section className="s-group"><div className="s-head"><h2>{say('대화')}</h2></div>
    <Choice name={say('보내기')} of="send" choices={[['enter', keyName('Enter')], ['ctrl-enter', keyName('Ctrl+Enter')]]}/>
    <Choice name={say('카드에 답한 뒤')} of="after_answer" choices={[['stay', say('그대로')], ['next', say('다음 확인할 대화로')]]}/>
    <Choice name={say('작업 과정')} of="work" choices={workLevels}/>
    <Choice name={say('생각')} of="think" choices={[['hide', say('숨기기')], ['fold', say('접기')], ['open', say('펴기')]]}/>
    <Choice name={say('답이 나타나는 단위')} of="reveal" choices={[['letter', say('글자')], ['word', say('낱말')], ['paragraph', say('문단')]]}/>
    {check(say('부드럽게 떠오르기'), smooth, smooth => void save({smooth}))}
    {check(say('코드 줄바꿈'), wrap, wrap => void save({wrap}))}
    <AnswerPreview key={reveal + smooth}/>
  </section>
}
