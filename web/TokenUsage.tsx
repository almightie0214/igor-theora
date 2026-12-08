import type { UsageTotals } from './api'
import { compact } from './detail'

export const hasTokens = (u: UsageTotals) => u.new_input !== 0 || u.cached_input !== 0 || u.output !== 0

export function TokenUsage({usage: u, showHits = false}: {usage: UsageTotals; showHits?: boolean}) {
  if (!hasTokens(u)) return null
  const facts = ['새 입력 ' + u.new_input.toLocaleString(), '출력 ' + u.output.toLocaleString(),
    '캐시 적중 입력 ' + u.cached_input.toLocaleString()]
  if (u.cache_percent !== null) facts.push('캐시 적중률 ' + u.cache_percent.toFixed(1) + '%')
  if (u.cache_unknown) facts.push('캐시 모름 ' + u.cache_unknown + '건')
  return <span className="token-usage" title={facts.join(' · ')} aria-label={facts.join(' · ')}>
    <span>{compact(u.new_input)}</span> · <span>{compact(u.output)}</span>
    {showHits && <> · <span>{compact(u.cached_input)}</span></>}
    {u.cache_percent !== null && <> · <span className="cache-percent">{Math.round(u.cache_percent)}%</span></>}
    {u.cache_unknown > 0 && <small> · ?{compact(u.cache_unknown)}</small>}
  </span>
}
