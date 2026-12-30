import { memo, useLayoutEffect, useSyncExternalStore } from 'react'
import type { View } from './conversation'
import { timeOf } from './detail'
import type { StreamPart } from './events'
import { CopyButton } from './icons'
import { LiveMarkdown, ReadAloud } from './Markdown'
import { withoutNext } from './NextWords'
import { say } from './text'
import type { LiveReply } from './useChat'
import { Working } from './Working'

const Paragraph = memo(function Paragraph({part, side}: {part: StreamPart; side: boolean}) {
  const text = withoutNext(part.text)
  return <div className="msg"><LiveMarkdown text={text}/>{!side && <>
    <ReadAloud text={text} ended={part.ended !== undefined}/><span className="message-meta">
      <time dateTime={part.at}>{timeOf(part.at)}</time><CopyButton text={text} label={say('답변 복사')}/></span></>}</div>
})

/** The conversation and the question beside it both leave their history and input alone while the reply grows. */
export function ReplyTail({live, view, working, navigate, follow}: {
  live: LiveReply; view: View; working: boolean; navigate?: (path: string) => void; follow: () => void
}) {
  const {parts, output} = useSyncExternalStore(live.subscribe, live.read)
  useLayoutEffect(follow, [parts, output, follow])
  return <>{parts.map((part, i) => <Paragraph part={part} key={i} side={!navigate}/>)}
    {working && <Working view={view} last={output} navigate={navigate}/>}</>
}

export function ReplyDot({live, working}: {live: LiveReply; working: boolean}) {
  const streaming = useSyncExternalStore(live.subscribe, live.hasParts)
  return working || streaming ? <i className="dot run"/> : null
}
