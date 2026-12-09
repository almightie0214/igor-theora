import { rowTime, type Session } from './detail'
import { sessionPath } from './transcript'
import { useRead } from './useRead'

export function Reports({task, s, version}: {task: string; s: Session; version: number}) {
  const read = useRead<{at: string; text: string; final: boolean}[]>(sessionPath(task, s) + '/reports', s.ended_at || version)
  return <>{!read && <div role="status" className="dim">읽는 중…</div>}
    {read?.error && <div role="alert" className="interp">{read.error}</div>}
    {read?.data?.map((row, i) => <div className="report-row" key={i}><time dateTime={row.at} title={row.at}>{rowTime(row.at)}</time>
      {row.final ? <strong>{row.text}</strong> : <span>{row.text}</span>}</div>)}</>
}
