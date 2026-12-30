import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { keyName } from './actions'
import { LiveMarkdown } from './Markdown'
import { usePreferences, workLevels, type Preferences } from './preferences'
import './settings.css'
import { DesktopSettings } from './DesktopSettings'
import { ConfirmAction } from './Modal'
import { hasFont, ownFont, setLook, useLook } from './look'
import type { Accent } from './preferences'
import { CheckSetting, ChoiceSetting, Setting } from './Setting'
import { settingRows } from './settingRows'
import { useViewWidth } from './useColumns'
import { language, say } from './text'
import { VoiceSettings } from './VoiceSettings'

/** The screen, the conversations, and what is put away or deleted by itself. */
export function GeneralSettings() {
  const {theme, accent, diff, languages, error, save} = usePreferences()
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('화면')}</h2></div>
      {error && <p role="alert" className="banner err">{error}</p>}
      <ChoiceSetting of="theme" value={theme} choices={[['light', say('라이트')], ['dark', say('다크')], ['system', say('시스템')]]} choose={theme => void save({theme})}/>
      <Setting of="accent"><div className="s-end swatches" role="group" aria-label={settingRows.accent.name}>{accents.map(([id, name]) =>
        <button type="button" key={id} className={'swatch-pick of-' + id} aria-label={name} title={name} aria-pressed={accent === id} onClick={() => void save({accent: id})}/>)}</div></Setting>
      <ChoiceSetting of="diff" value={diff} choices={[['green', <><i className="two-colours"/>{say('초록과 빨강')}</>], ['blue', <><i className="two-colours blue"/>{say('파랑과 주황')}</>]]} choose={diff => void save({diff})}/>
      {!!languages.length && <ChoiceSetting of="language" value={language} choices={languages.map(l => [l.id, l.name] as const)} choose={language => void save({language})}/>}
      <Font of="font"/><Font of="mono"/>
    </section>
    <ChatSettings/>
    <VoiceSettings/>
    <DesktopSettings/>
    <Cleanup/>
  </>
}

const accents: [Accent, string][] = [['blue', say('파랑')], ['teal', say('청록')], ['green', say('초록')], ['violet', say('보라')], ['pink', say('분홍')], ['orange', say('주황')]]

/** A font of this device by its name. One it does not have is told of, and the console's own is used. */
function Font({of}: {of: 'font' | 'mono'}) {
  const name = useLook()[of]
  const keep = (box: HTMLInputElement) => setLook({[of]: box.value.trim()})
  return <Setting of={of} note={!hasFont(name) && <span role="alert">{say('이 기기에 없는 글꼴입니다')}</span>}>
    <input key={name} className="s-end font-name" defaultValue={name} placeholder={ownFont[of]} aria-label={settingRows[of].name} maxLength={80} spellCheck={false} autoComplete="off"
      onBlur={e => keep(e.currentTarget)} onKeyDown={e => {if (e.key === 'Enter' && !e.nativeEvent.isComposing) keep(e.currentTarget)}}/></Setting>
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
  const {size, width} = useLook(), phone = useViewWidth() < 760
  return <section className="s-group"><div className="s-head"><h2>{say('대화')}</h2><small>{phone ? say('글자 크기는 이 기기에만') : say('글자 크기와 폭은 이 기기에만')}</small></div>
    <ChoiceSetting of="size" value={size} choices={[[13, say('작게')], [14, say('보통')], [16, say('크게')], [18, say('아주 크게')]]} choose={size => setLook({size})}/>
    {!phone && <ChoiceSetting of="width" value={width} choices={[['normal', say('보통')], ['wide', say('넓게')], ['full', say('창 끝까지')]]} choose={width => setLook({width})}/>}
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
