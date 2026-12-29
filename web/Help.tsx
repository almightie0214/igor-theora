import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { keyName, pressed, useHeldKeys } from './actions'
import { Icon, IconButton } from './icons'
import { AllBack, KeyList } from './KeyList'
import { language, say } from './text'
import { useViewWidth } from './useColumns'

const topics = [
  [say('대화 시작하기'), say('프로젝트를 고르고 할 일을 말합니다. 모델과 권한 모드는 가장 최근 대화를 따릅니다.')],
  [say('권한 모드'), say('묻기, 자동, 전체 권한이 무엇을 허락하는지 봅니다.')],
  [say('Task 맡기기'), say('오래 걸리는 일을 따로 돌리고 결과를 받습니다.')],
  [say('계정과 한도'), say('여러 계정을 잇고 남은 한도를 봅니다.')],
  [say('폰에서 쓰기'), say('같은 콘솔을 폰에서 엽니다.')],
]
export type HelpTab = 'keys' | 'guide'

// The assistant does not know the console it runs in, so a question takes along what the README tells the person who uses it.
// Each README marks those sections itself. Only the one in the chosen language is downloaded; README.md is the Korean one.
const mark = '<!-- guide -->\n\n'
const readmes = import.meta.glob<string>('../README*.md', {query: '?raw', import: 'default'})
const readme = await (readmes[`../README.${language}.md`] ?? readmes['../README.md'])()
const manual = () => new File(readme.split(/^(?=## )/m).filter(part => part.includes(mark)).map(part => part.replace(mark, '')), say('Theora 사용 안내') + '.md')

/** The shortcuts, found by name or by the key itself, and a short guide whose questions go to the message box. */
export default function Help({tab, choose, ask, close}: {tab: HelpTab; choose: (tab: HelpTab) => void; ask: (question: string, about: File) => void; close: () => void}) {
  const [question, setQuestion] = useState(''), [query, setQuery] = useState(''), [finding, setFinding] = useState(false)
  const phone = useViewWidth() < 760
  // In the search box a key with Ctrl or Alt is what is looked for.
  useHeldKeys(finding ? e => !/^(?:Control|Alt|Shift|Meta)$/.test(e.key) && (e.ctrlKey || e.metaKey || e.altKey || /^F\d+$/.test(e.key)) && setQuery(keyName(pressed(e))) : undefined)
  return <Dialog isOpen className="help-win" aria-label={say('도움말')} onOpenChange={open => {if (!open) close()}}>
    <header><div className="find-kinds" role="group" aria-label={say('도움말')}>{([['keys', say('단축키')], ['guide', say('사용 안내')]] as const).map(([id, name]) =>
      <button key={id} aria-pressed={id === tab} data-autofocus={(phone || tab === 'guide') && id === tab || undefined} onClick={() => choose(id)}>{name}</button>)}</div>
      {tab === 'keys' && <><label className="set-find"><Icon name="search"/><input data-autofocus={!phone || undefined} aria-label={say('단축키 찾기')} placeholder={phone ? say('이름으로 찾기') : say('이름을 치거나 키를 누르세요')} autoComplete="off" spellCheck={false}
        value={query} onFocus={() => setFinding(true)} onBlur={() => setFinding(false)} onChange={e => setQuery(e.target.value)}/></label>{!phone && <AllBack/>}</>}
      <IconButton name="close" label={say('닫기')} onClick={close}/></header>
    {tab === 'keys' ? <KeyList query={query}/> :
      <div className="guide">
        <form onSubmit={e => {e.preventDefault(); if (question.trim()) ask(question.trim(), manual())}}>
          <input aria-label={say('도우미에게 묻기')} placeholder={say('도우미에게 묻기')} value={question} onChange={e => setQuestion(e.target.value)}/>
          <button className="btn" disabled={!question.trim()}>{say('묻기#질문')}</button></form>
        {topics.map(([name, about]) => <button key={name} className="guide-row" onClick={() => ask(say('Theora 사용법: {name}', {name}), manual())}>{name}<small>{about}</small></button>)}
      </div>}
  </Dialog>
}
