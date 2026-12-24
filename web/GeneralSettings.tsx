import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { keyName } from './actions'
import { LiveMarkdown } from './Markdown'
import { usePreferences, workLevels, type Preferences } from './preferences'
import './settings.css'
import { DesktopSettings } from './DesktopSettings'
import { ConfirmAction } from './Modal'
import { CheckSetting, ChoiceSetting } from './Setting'
import { language, say } from './text'

/** The screen, the conversations, and what is put away or deleted by itself. */
export function GeneralSettings() {
  const {theme, languages, error, save} = usePreferences()
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('화면')}</h2></div>
      {error && <p role="alert" className="banner err">{error}</p>}
      <ChoiceSetting of="theme" value={theme} choices={[['light', say('라이트')], ['dark', say('다크')], ['system', say('시스템')]]} choose={theme => void save({theme})}/>
      {!!languages.length && <ChoiceSetting of="language" value={language} choices={languages.map(l => [l.id, l.name] as const)} choose={language => void save({language})}/>}
    </section>
    <ChatSettings/>
    <DesktopSettings/>
    <Cleanup/>
  </>
}

function Cleanup() {
  const {archive_after, awake, save} = usePreferences()
  return <section className="s-group"><div className="s-head"><h2>{say('정리와 전원')}</h2></div>
    <ChoiceSetting of="archiveAfter" value={archive_after} choices={[[0, say('안 함')], [7, say('{n}일', {n: 7})], [14, say('{n}일', {n: 14})], [30, say('{n}일', {n: 30})]]} choose={archive_after => void save({archive_after})}/>
    <DeleteAfter/>
    <ChoiceSetting of="awake" value={awake} choices={[['power', say('전원 연결 때만')], ['always', say('늘')], ['never', say('안 함')]]} choose={awake => void save({awake})}/>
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
  return <><ChoiceSetting of="deleteAfter" value={days} choose={next => void choose(next)}
    choices={[[0, say('안 함')], [30, say('{n}일', {n: 30})], [90, say('{n}일', {n: 90})], [365, say('1년')]]}/>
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

function ChatSettings() {
  const {send, after_answer, work, think, reveal, smooth, wrap, save} = usePreferences()
  return <section className="s-group"><div className="s-head"><h2>{say('대화')}</h2></div>
    <ChoiceSetting of="send" value={send} choices={[['enter', keyName('Enter')], ['ctrl-enter', keyName('Ctrl+Enter')]]} choose={send => void save({send})}/>
    <ChoiceSetting of="afterAnswer" value={after_answer} choices={[['stay', say('그대로')], ['next', say('다음 확인할 대화로')]]} choose={after_answer => void save({after_answer})}/>
    <ChoiceSetting of="work" value={work} choices={workLevels} choose={work => void save({work})}/>
    <ChoiceSetting of="think" value={think} choices={[['hide', say('숨기기')], ['fold', say('접기')], ['open', say('펴기')]]} choose={think => void save({think})}/>
    <ChoiceSetting of="reveal" value={reveal} choices={[['letter', say('글자')], ['word', say('낱말')], ['paragraph', say('문단')]]} choose={reveal => void save({reveal})}/>
    <CheckSetting of="smooth" on={smooth} change={smooth => void save({smooth})}/>
    <CheckSetting of="wrap" on={wrap} change={wrap => void save({wrap})}/>
    <AnswerPreview key={reveal + smooth}/>
  </section>
}
