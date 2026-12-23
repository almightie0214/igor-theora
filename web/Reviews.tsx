import type { Disposition, Finding, PieceReview } from './detail'
import { withSecrets } from './Secret'
import { say } from './text'

function Treatment({ disposition }: { disposition: Disposition }) {
  return <><div><b>{say('처리')}{' · '}{disposition.action === 'fixed' ? say('수정') : say('거절')}</b> {withSecrets(disposition.reason)}</div>
    {disposition.cause && <div><b>{say('원인 조사')}</b> {withSecrets(disposition.cause)}</div>}</>
}

export function Findings({ findings, review }: { findings: Finding[]; review?: PieceReview }) {
  const dispositions = new Map(review?.dispositions?.map(d => [d.number, d]))
  const checks = new Map(review?.checks?.map(c => [c.number, c]))
  return <ol className="review-findings">{findings.map(f => {
    const disposition = dispositions.get(f.number), check = checks.get(f.number)
    return <li key={f.number} value={f.number}><b>{f.location}</b>
      {f.reraises != null && <span className="dim">{' · '}{say('이전 지적 {reraises}번', {reraises: f.reraises})}</span>}
      <div><b>{say('관찰')}</b> {withSecrets(f.observation)}</div><div><b>{say('기대')}</b> {withSecrets(f.expected)}</div>
      {disposition && <Treatment disposition={disposition}/>}
      {check && <div><b>{say('원인 확인')}{' · '}{check.closed ? say('해결') : say('미해결')}</b> {withSecrets(check.reason)}</div>}
    </li>
  })}</ol>
}

export function ReviewHistory({ reviews }: { reviews: PieceReview[] }) {
  return reviews.map((review, i) => <details key={i} className="review-history">
    <summary>{say('리뷰 {n}', {n: i + 1})}{' · '}{review.findings.length ? say('지적 {n}건', {n: review.findings.length}) : say('통과')}</summary>
    {!!review.findings.length && <Findings findings={review.findings} review={review}/>}
  </details>)
}
