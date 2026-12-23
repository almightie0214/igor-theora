import { useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { actionIds, actionName, actions, groups, keyFor, keyNow, Keys } from './actions'
import { IconButton } from './icons'
import { usePreferences } from './preferences'
import { say } from './text'
import readme from '../README.md?raw'

const topics = [
  [say('대화 시작하기'), say('프로젝트를 고르고 할 일을 말합니다. 모델과 권한 모드는 가장 최근 대화를 따릅니다.')],
  [say('권한 모드'), say('묻기, 자동, 전체 권한이 무엇을 허락하는지 봅니다.')],
  [say('Task 맡기기'), say('오래 걸리는 일을 따로 돌리고 결과를 받습니다.')],
  [say('계정과 한도'), say('여러 계정을 잇고 남은 한도를 봅니다.')],
  [say('폰에서 쓰기'), say('같은 콘솔을 폰에서 엽니다.')],
]
export type HelpTab = 'keys' | 'guide'

// The assistant does not know the console it runs in, so a question takes along what the README tells the person who uses it.
const manual = () => new File(readme.split(/^(?=## )/m).filter(part => /^## (모델 연결|Task 운영 통제|시작하기|콘솔 접속과 종료)/.test(part)), say('Theora 사용 안내') + '.md')

/** The shortcuts, read from the one list of acts, and a short guide whose questions go to the message box. */
export default function Help({tab, choose, ask, close}: {tab: HelpTab; choose: (tab: HelpTab) => void; ask: (question: string, about: File) => void; close: () => void}) {
  const {send} = usePreferences()
  const [question, setQuestion] = useState('')
  return <Dialog isOpen className="help-win" aria-label={say('도움말')} onOpenChange={open => {if (!open) close()}}>
    <header><div className="find-kinds" role="group" aria-label={say('도움말')}>{([['keys', say('단축키')], ['guide', say('사용 안내')]] as const).map(([id, name]) =>
      <button key={id} aria-pressed={id === tab} data-autofocus={id === tab || undefined} onClick={() => choose(id)}>{name}</button>)}</div>
      <IconButton name="close" label={say('닫기')} onClick={close}/></header>
    {tab === 'keys' ? <div className="key-groups">{Object.entries(groups).map(([group, name]) => <section key={group}><h3>{name}</h3>
      {actionIds.filter(id => actions[id].group === group && keyNow(id)).map(id => <div className="key-line" key={id}><span>{actionName(actions[id])}</span><Keys of={keyFor(id, send)!}/></div>)}
    </section>)}</div> :
      <div className="guide">
        <form onSubmit={e => {e.preventDefault(); if (question.trim()) ask(question.trim(), manual())}}>
          <input aria-label={say('도우미에게 묻기')} placeholder={say('도우미에게 묻기')} value={question} onChange={e => setQuestion(e.target.value)}/>
          <button className="btn" disabled={!question.trim()}>{say('묻기')}</button></form>
        {topics.map(([name, about]) => <button key={name} className="guide-row" onClick={() => ask(say('Theora 사용법: {name}', {name}), manual())}>{name}<small>{about}</small></button>)}
      </div>}
  </Dialog>
}
