import type { UsageTotals } from './api'
import { compact } from './detail'

export function usageStatus(u:UsageTotals) {
  const cli = u.cli ?? 0
  const native = cli - (u.host_cli ?? 0)
  const isolation = !native ? '격리 모드에서 theora-srt' : native < u.calls ? '격리 모드에서 theora-srt + 에이전트 자체 격리' : '에이전트 자체 격리'
  const connection = (!cli ? 'API' : cli < u.calls ? 'API + CLI' : 'CLI') + ' · ' + isolation
  return connection + (u.subscriptions ? ' · 구독 한도' : '') + (u.unknown ? ` · 확인 불가 ${u.unknown}건` : ' · 보고됨')
}

export const hasTokens = (u: UsageTotals) => u.input !== 0 || u.output !== 0 || !!u.unknown || !!u.cli

/** A figure some calls may not have reported: — when none did, a trailing + when only some did. */
export function reported(n: number, unknown: number, calls: number) {
  if (calls && unknown === calls) return {text: '—', exact: '모름', title: '기록 없음'}
  const exact = n.toLocaleString() + (unknown ? '+' : '')
  return {text: compact(n) + (unknown ? '+' : ''), exact, title: unknown ? exact + ' · ' + unknown.toLocaleString() + '건은 기록 없음' : exact}
}

export const hitRate = (u: UsageTotals) => u.cache_percent === null ? '—' : Math.round(u.cache_percent) + '%'

/** Input with cache, output and cache hit rate; the parts of input and what was not reported are in the title. */
export function TokenUsage({usage: u}: {usage: UsageTotals}) {
  if (!hasTokens(u)) return null
  const status = usageStatus(u)
  if (u.unknown === u.calls && u.calls) return <span className="token-usage">{status}</span>
  const facts = ['입력 ' + u.input.toLocaleString(), '새 입력 ' + u.new_input.toLocaleString(),
    '캐시 적중 ' + reported(u.cached_input, u.cache_unknown, u.calls).exact,
    '캐시 쓰기 ' + reported(u.cache_write, u.cache_write_unknown, u.calls).exact,
    '출력 ' + u.output.toLocaleString(), '적중률 ' + (u.cache_percent === null ? '모름' : u.cache_percent.toFixed(1) + '%')]
  facts.push(status)
  if (u.cache_unknown) facts.push('캐시 적중 기록 없음 ' + u.cache_unknown.toLocaleString() + '건')
  if (u.cache_write_unknown) facts.push('캐시 쓰기 기록 없음 ' + u.cache_write_unknown.toLocaleString() + '건')
  return <span className="token-usage" title={facts.join(' · ')} aria-label={facts.join(' · ')}>
    {!!u.cli && <><span className="usage-tag">{u.subscriptions ? 'CLI · 구독 한도' : 'CLI'}</span> · </>}<span>{compact(u.input)}</span> · <span>{compact(u.output)}</span> · <span className="cache-percent">{hitRate(u)}</span>
  </span>
}
