import { useState } from 'react'
import { Popover } from '@astryxdesign/core/Popover'
import type { Spent } from './conversation'
import { compact, duration } from './detail'
import { useConnection } from './connection'
import { targetLabel } from './models'
import { PageLink, siteOf } from './Steps'
import { say } from './text'

/** The web pages an answer was written from: four names, and all addresses when one is pressed. */
export function Sources({pages}: {pages: string[]}) {
  const [open,setOpen] = useState(false)
  return <Popover label={say('출처')} placement="above" padding={0} hasCloseButton={false} className="pick-pop" isOpen={open} onOpenChange={setOpen}
    content={open && <div className="pick-list srcpop">{pages.map(url => <PageLink url={url} key={url}/>)}</div>}>
    {({ref, ...trigger}) => <div className="srcs" ref={ref}>
      {pages.slice(0,4).map(url => <button type="button" key={url} title={url} {...trigger}>{siteOf(url)}</button>)}
      {pages.length > 4 && <button type="button" {...trigger}>{say('외 {n}', {n: pages.length-4})}</button>}</div>}
  </Popover>
}

const exact = (n: number) => n.toLocaleString()
/** What a turn took. A model that does not report its tokens leaves them out. */
export function SpentLine({spent, model}: {spent: Spent; model?: boolean}) {
  const tokens = spent.new_input + spent.output, how = useConnection()(spent.provider)
  return <>{model && spent.model && <><span className="tm">{targetLabel({provider: spent.provider, model: spent.model})} {spent.effort}</span>{how && <span className="tm">{how}</span>}</>}
    {spent.ms >= 1000 && <span className="tm">{duration(spent.ms)}</span>}
    {tokens > 0 && <span className="tm" title={[say('새 입력 {n}', {n: exact(spent.new_input)}),say('캐시에서 읽음 {n}', {n: exact(spent.cached_input)}),say('출력 {n}', {n: exact(spent.output)})].join('\n')}>
      {say('토큰 {n}', {n: compact(tokens)})}</span>}</>
}
