import { useContext, useState } from 'react'
import { conversationEndpoint } from './api'
import { forkOff } from './fork'
import { Fresh, Kept, Packed, Switched } from './ChatLines'
import { decisions, type Item } from './conversation'
import { timeOf } from './detail'
import { FileChips } from './FileChips'
import { CopyButton, Icon, IconButton } from './icons'
import { ImageViewer } from './ImageViewer'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { Leads } from './open'
import { undoBack } from './rewind'
import { hideSecrets } from './Secret'
import { deeds } from './Steps'
import { say } from './text'
import { toastFailure } from './Toast'
import { useRead } from './useRead'

/** Where the person went back. What they went back over opens there, to be read and copied. */
export function Rewound({item, conversation}: {item: Item; conversation: string}) {
  const [open, setOpen] = useState(false), [busy, setBusy] = useState(false)
  const {again, words, files, undo, open: undoable} = item.rewound!
  async function back() {
    setBusy(true)
    try { await undoBack(conversation, item.id, undo) } catch (e) { toastFailure(e) } finally { setBusy(false) }
  }
  return <div className="rewound"><div className="rewound-head"><button type="button" aria-expanded={open} onClick={() => setOpen(!open)}><Icon name="chev" className="chev"/><Icon name={again ? 'refresh' : 'rewind'}/>
      <span>{[...again ? [say('다시 받음')] : [say('되감음'), words > 0 && say('말 {n}개', {n: words})], files > 0 && say('파일 {n}개 되돌림', {n: files}), again && (open ? say('앞의 답 접기') : say('앞의 답 보기'))].filter(Boolean).join(' · ')}</span></button>
      {undoable && <button type="button" className="btn" disabled={busy} onClick={() => void back()}>{say('실행 취소')}</button>}</div>
    {open && <Over path={conversationEndpoint(conversation) + '/rewound/' + item.id} conversation={conversation}/>}</div>
}

function Over({path, conversation}: {path: string; conversation: string}) {
  const read = useRead<{items: Item[]}>(path, 0)
  if (read?.error) return <p role="alert">{read.error}</p>
  return read?.data ? <div className="rewound-over">{read.data.items.map(it => <Gone key={it.id} item={it} conversation={conversation}/>)}</div> : <Loading/>
}

function Gone({item: it, conversation}: {item: Item; conversation: string}) {
  const {go} = useContext(Leads)
  const meta = <span className="message-meta"><time dateTime={it.recorded_at}>{timeOf(it.recorded_at)}</time><CopyButton text={it.text ?? ''} label={it.kind === 'human' ? say('내 메시지 복사') : say('답변 복사')}/>
    {it.kind === 'assistant' && <IconButton name="branch" label={say('여기서 새 대화로')} onClick={() => void forkOff(conversation, it.id, go).catch(toastFailure)}/>}</span>
  switch (it.kind) {
    case 'human': return <div className="msg me">{meta}<div>{it.text && <Markdown text={it.text}/>}
      {!!it.images?.length && <ImageViewer images={it.images.map((url, i) => ({url, name: say('붙인 이미지 {n}', {n: i + 1}), about: say('붙인 이미지 {n}', {n: i + 1})}))}/>}
      {!!it.files?.length && <FileChips files={it.files}/>}</div></div>
    case 'assistant': return <div className="msg"><Markdown text={it.text ?? ''}/>{meta}</div>
    case 'tools': return <div className="flow"><Icon name="rows"/><span>{deeds(it.calls ?? [])}</span></div>
    case 'rewind': return <Rewound item={it} conversation={conversation}/>
    case 'chapter': return <div className="chapter">{hideSecrets(it.text ?? '')}</div>
    case 'fresh': return <Fresh item={it} conversation={conversation}/>
    case 'compact': return <Packed item={it}><Kept path={conversationEndpoint(conversation) + '/compactions/' + it.id}/></Packed>
    case 'switch': return <Switched item={it}/>
    case 'plan': return it.data && 'tool' in it.data ? <div className="flow"><Icon name="plan"/><span>{say('계획')}</span><b>{it.text}</b></div> : null
    case 'permission': return it.data && 'decision' in it.data ? <div className="flow"><Icon name="shield"/><span>{decisions[it.data.decision] || it.data.decision}</span>{it.data.asked ? <span>{hideSecrets(it.data.asked)}</span> : <code>{hideSecrets(it.text ?? '')}</code>}</div> : null
    case 'task': return <div className="flow"><Icon name="cube"/><b>{it.task}</b></div>
    case 'done': return null
    default: return it.text ? <div className="flow">{it.text}</div> : null
  }
}
