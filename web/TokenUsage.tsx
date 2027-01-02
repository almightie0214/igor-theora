import type { UsageTotals } from './api'
import { connections, type Connection } from './connection'
import { compact } from './detail'
import { say } from './text'

/** How the calls were answered. */
function waysOf({calls, cli = 0, subscriptions = 0, agents = 0}: UsageTotals) {
  const ways: (Connection & {calls: number})[] = [{subscription: true, calls: subscriptions + agents - cli}, {subscription: true, transport: 'cli', calls: cli - agents},
    {calls: calls - subscriptions - agents}, {transport: 'cli', calls: agents}]
  return ways.filter(way => way.calls > 0)
}

export function usageStatus(u:UsageTotals) {
  const cli = u.cli ?? 0
  const native = cli - (u.host_cli ?? 0)
  const isolation = !native ? say('격리 모드에서 theora-srt') : native < u.calls ? say('격리 모드에서 theora-srt + 에이전트 자체 격리') : say('에이전트 자체 격리')
  return [connections(waysOf(u)).join(', '), cli > 0 && !native && say('Theora 도구만 사용'), isolation, u.unknown ? say('확인 불가 {n}건', {n: u.unknown}) : say('보고됨')].filter(Boolean).join(' · ')
}

export const hasTokens = (u: UsageTotals) => u.input !== 0 || u.output !== 0 || !!u.unknown || !!u.cli

/** A figure some calls may not have reported: — when none did, a trailing + when only some did. */
export function reported(n: number, unknown: number, calls: number) {
  if (calls && unknown === calls) return {text: '—', exact: say('모름'), title: say('기록 없음')}
  const exact = n.toLocaleString() + (unknown ? '+' : '')
  return {text: compact(n) + (unknown ? '+' : ''), exact, title: unknown ? say('{exact} · {unknown}건은 기록 없음', {exact, unknown: unknown.toLocaleString()}) : exact}
}

export const hitRate = (u: UsageTotals) => u.cache_percent === null ? '—' : Math.round(u.cache_percent) + '%'

/** Input with cache, output and cache hit rate; the parts of input and what was not reported are in the title. */
export function TokenUsage({usage: u}: {usage: UsageTotals}) {
  if (!hasTokens(u)) return null
  const status = usageStatus(u)
  if (u.unknown === u.calls && u.calls) return <span className="token-usage">{status}</span>
  const facts = [say('입력 {input}', {input: u.input.toLocaleString()}), say('새 입력 {new_input}', {new_input: u.new_input.toLocaleString()}),
    say('캐시 적중 {exact}', {exact: reported(u.cached_input, u.cache_unknown, u.calls).exact}),
    say('캐시 쓰기 {exact}', {exact: reported(u.cache_write, u.cache_write_unknown, u.calls).exact}),
    say('출력 {output}', {output: u.output.toLocaleString()}), u.cache_percent === null ? say('적중률 모름') : say('적중률 {percent}%', {percent: u.cache_percent.toFixed(1)})]
  facts.push(status)
  if (u.cache_unknown) facts.push(say('캐시 적중 기록 없음 {cache_unknown}건', {cache_unknown: u.cache_unknown.toLocaleString()}))
  if (u.cache_write_unknown) facts.push(say('캐시 쓰기 기록 없음 {cache_write_unknown}건', {cache_write_unknown: u.cache_write_unknown.toLocaleString()}))
  return <span className="token-usage" title={facts.join(' · ')} aria-label={facts.join(' · ')}>
    {!!u.cli && <><span className="usage-tag">{connections(waysOf(u).filter(way => way.transport === 'cli')).join(', ')}</span> · </>}<span>{compact(u.input)}</span> · <span>{compact(u.output)}</span> · <span className="cache-percent">{hitRate(u)}</span>
  </span>
}
