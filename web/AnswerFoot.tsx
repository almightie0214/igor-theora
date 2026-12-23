import type { Spent } from './conversation'
import { compact, duration } from './detail'
import { useMenu } from './menu'
import { modelLabel } from './ModelPicker'
import { PageLink, siteOf } from './Steps'
import { say } from './text'

/** The web pages an answer was written from: four names, and all addresses when one is pressed. */
export function Sources({pages}: {pages: string[]}) {
  const {show,setShow,box,onKeyDown} = useMenu<HTMLDivElement>()
  const toggle = {'aria-haspopup': 'menu', 'aria-expanded': show, onClick: () => setShow(!show)} as const
  return <div className="srcs" ref={box} onKeyDown={onKeyDown}>
    {pages.slice(0,4).map(url => <button type="button" key={url} title={url} {...toggle}>{siteOf(url)}</button>)}
    {pages.length > 4 && <button type="button" {...toggle}>{say('외 {n}', {n: pages.length-4})}</button>}
    {show && <div className="menu on card" role="menu" aria-label={say('출처')}>{pages.map(url => <PageLink url={url} role="menuitem" key={url}/>)}</div>}
  </div>
}

const exact = (n: number) => n.toLocaleString()
/** What a turn took. A model that does not report its tokens leaves them out. */
export function SpentLine({spent, model}: {spent: Spent; model?: boolean}) {
  const tokens = spent.new_input + spent.output
  return <>{model && spent.model && <span className="tm">{modelLabel(spent.model,spent.provider ?? '')} {spent.effort}</span>}
    {spent.ms >= 1000 && <span className="tm">{duration(spent.ms)}</span>}
    {tokens > 0 && <span className="tm" title={[say('새 입력 {n}', {n: exact(spent.new_input)}),say('캐시에서 읽음 {n}', {n: exact(spent.cached_input)}),say('출력 {n}', {n: exact(spent.output)})].join('\n')}>
      {say('토큰 {n}', {n: compact(tokens)})}</span>}</>
}
