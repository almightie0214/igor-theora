import type { Disposition, Finding, PieceReview } from './detail'

function Treatment({ disposition, revised }: { disposition: Disposition; revised?: boolean }) {
  return <><div><b>{revised ? '재처리' : '처리'} · {disposition.action === 'fixed' ? '수정' : '거절'}</b> {disposition.reason}</div>
    {disposition.cause && <div><b>원인 조사</b> {disposition.cause}</div>}</>
}

export function Findings({ findings, review }: { findings: Finding[]; review?: PieceReview }) {
  const dispositions = new Map(review?.dispositions?.map(d => [d.number, d]))
  const checks = new Map(review?.checks?.map(c => [c.number, c]))
  const revised = new Map(review?.revised_dispositions?.map(d => [d.number, d]))
  return <ol className="review-findings">{findings.map(f => {
    const disposition = dispositions.get(f.number), check = checks.get(f.number), revision = revised.get(f.number)
    return <li key={f.number} value={f.number}><b>{f.location}</b>
      {f.reraises != null && <span className="dim"> · 이전 지적 {f.reraises}번</span>}
      <div><b>관찰</b> {f.observation}</div><div><b>기대</b> {f.expected}</div>
      {disposition && <Treatment disposition={disposition}/>}
      {check && <div><b>원인 확인 · {check.closed ? '해결' : '미해결'}</b> {check.reason}</div>}
      {revision && <Treatment disposition={revision} revised/>}
    </li>
  })}</ol>
}

export function ReviewHistory({ reviews }: { reviews: PieceReview[] }) {
  return reviews.map((review, i) => <details key={i} className="review-history">
    <summary>리뷰 {i + 1} · {review.findings.length ? '지적 ' + review.findings.length + '건' : '통과'}</summary>
    {!!review.findings.length && <Findings findings={review.findings} review={review}/>}
  </details>)
}
