import { useEffect, useState } from 'react'
import { keyName } from './actions'
import { LiveMarkdown, Markdown } from './Markdown'
import { usePreferences, workLevels, type Accent } from './preferences'
import { hasFont, ownFont, setLook, useLook } from './look'
import { CheckSetting, ChoiceSetting, FieldSetting, InnerPage, OpenRow, Setting } from './Setting'
import { innerPath, settingRows } from './settingRows'
import { useViewWidth } from './useColumns'
import { language, say } from './text'

/** How the console looks, and how a conversation is had in it. */
export function ScreenSettings({inner, go}: {inner: string; go: (address: string) => void}) {
  const {theme, accent, diff, languages, send, after_answer, error, save} = usePreferences()
  const {size, width} = useLook(), phone = useViewWidth() < 760
  const failure = error && <p role="alert" className="banner err">{error}</p>
  if (inner === 'answers') return <InnerPage title={settingRows.answers.name} back={() => go('/settings/screen')}>{failure}<AnswerSettings/></InnerPage>
  return <>{failure}
    <section className="s-group"><div className="s-head"><h2>{say('화면')}</h2></div>
      <ChoiceSetting of="theme" value={theme} choices={[['light', say('라이트')], ['dark', say('다크')], ['system', say('시스템')]]} choose={theme => void save({theme})}/>
      <Setting of="accent"><div className="s-end swatches" role="group" aria-label={settingRows.accent.name}>{accents.map(([id, name]) =>
        <button type="button" key={id} className={'swatch-pick of-' + id} aria-label={name} title={name} aria-pressed={accent === id} onClick={() => void save({accent: id})}/>)}</div></Setting>
      <ChoiceSetting of="diff" note={say('코드에서 더한 줄과 지운 줄')} value={diff} choices={[['green', <><i className="two-colours"/>{say('초록과 빨강')}</>], ['blue', <><i className="two-colours blue"/>{say('파랑과 주황')}</>]]} choose={diff => void save({diff})}/>
      {!!languages.length && <ChoiceSetting of="language" value={language} choices={languages.map(l => [l.id, l.name] as const)} choose={language => void save({language})}/>}
      <Font of="font"/><Font of="mono"/>
      <ChoiceSetting of="size" value={size} choices={[[13, say('작게')], [14, say('보통')], [16, say('크게')], [18, say('아주 크게')]]} choose={size => setLook({size})}/>
      <ChatPreview/>
    </section>
    <section className="s-group"><div className="s-head"><h2>{say('대화')}</h2></div>
      {!phone && <ChoiceSetting of="width" value={width} choices={[['normal', say('보통')], ['wide', say('넓게')], ['full', say('창 끝까지')]]} choose={width => setLook({width})}/>}
      <OpenRow of="answers" page="answers" note={say('작업 과정, 생각, 나타나는 방식, 코드 줄바꿈')} open={() => go(innerPath('answers'))}/>
      <ChoiceSetting of="send" value={send} choices={[['enter', keyName('Enter')], ['ctrl-enter', keyName('Ctrl+Enter')]]} choose={send => void save({send})}/>
      <ChoiceSetting of="afterAnswer" note={say('허락이나 질문에 답하고 나서 보일 화면')} value={after_answer} choices={[['stay', say('그대로')], ['next', say('다음 확인할 대화로')]]} choose={after_answer => void save({after_answer})}/>
    </section>
  </>
}

const accents: [Accent, string][] = [['blue', say('파랑')], ['teal', say('청록')], ['green', say('초록')], ['violet', say('보라')], ['pink', say('분홍')], ['orange', say('주황')]]

/** A piece of a conversation as it shows with what was chosen here, since the settings stand over the one behind them. */
function ChatPreview() {
  return <div className="chat-preview" aria-hidden="true" inert>
    <div className="msg me"><div><Markdown text={say('내가 보낸 말은 이 크기입니다.')}/></div></div>
    <div className="msg"><Markdown text={say('모델의 답도 같은 크기입니다. 코드는 `await save(draft)`처럼 코드 글꼴로 보입니다. 옆 막대, 메뉴, 설정 같은 다른 글자도 모두 같은 비율로 바뀝니다.')}/></div></div>
}

/** A font of this device by its name. One it does not have is told of, and the console's own is used. */
function Font({of}: {of: 'font' | 'mono'}) {
  const name = useLook()[of]
  return <FieldSetting of={of} note={!hasFont(name) && <span role="alert">{say('이 기기에 없는 글꼴입니다')}</span>} value={name} placeholder={ownFont[of]} maxLength={80} keep={name => setLook({[of]: name})}/>
}

function AnswerSettings() {
  const {work, think, reveal, smooth, wrap, save} = usePreferences()
  return <>
    <AnswerPreview key={reveal + smooth}/>
    <ChoiceSetting of="work" note={say('모델이 읽은 파일과 돌린 명령')} value={work} choices={workLevels} choose={work => void save({work})}/>
    <ChoiceSetting of="think" note={say('모델이 답하기 전에 한 추론의 요약')} value={think} choices={[['hide', say('숨기기')], ['fold', say('접기')], ['open', say('펴기')]]} choose={think => void save({think})}/>
    <ChoiceSetting of="reveal" value={reveal} choices={[['letter', say('글자')], ['word', say('낱말')], ['paragraph', say('문단')]]} choose={reveal => void save({reveal})}/>
    <CheckSetting of="smooth" on={smooth} change={smooth => void save({smooth})}/>
    <CheckSetting of="wrap" note={say('긴 코드 줄을 옆으로 밀지 않고 접습니다')} on={wrap} change={wrap => void save({wrap})}/>
  </>
}

const code = "if (draft.dirty && !(await confirm('" + say('저장하지 않은 글이 있습니다') + "'))) return keepEditing(draft, lastSavedVersion)"
const sample = say('이렇게 **나타납니다**. 문장이 끝날 때까지 `기호`가 번쩍이지 않습니다.') + '\n\n```ts\n' + code + '\n```\n\n' + say('다음 문단은 이어서 나옵니다.')
/** Writes a short answer the way the choices make it, with what came before it as far as they show that. */
function AnswerPreview() {
  const {work, think} = usePreferences(), [text, setText] = useState('')
  useEffect(() => setText(sample), [])
  return <div className="answer-preview" aria-hidden="true" inert>
    {think !== 'hide' && <div className="did">{say('생각')}{think === 'open' ? <p>{say('닫기 전에 저장 상태를 확인하는 곳이 한 군데뿐이다.')}</p> : ' ›'}</div>}
    {work !== 'answer' && <div className="did">{say('파일 {n}개 읽음', {n: 3}) + ' · ' + say('명령 {n}번', {n: 1})}{work === 'open' && <p>Editor.tsx<br/>npm test</p>}</div>}
    <LiveMarkdown text={text}/></div>
}
