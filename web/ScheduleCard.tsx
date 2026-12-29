import type { ReactNode } from 'react'
import { modelLabel } from './models'
import { inWords, readsOnly, thenNext, type Schedule } from './schedule'
import { withSecrets } from './Secret'
import { say } from './text'

type Spec = NonNullable<Schedule['spec']>
/** The Task that a schedule registers each time, in short. */
export const Specified = ({spec}: {spec: Spec}) => <><b>{spec.title}</b> <code>{spec.base}</code><br/>{withSecrets(spec.outcome)}</>

/** What the assistant asks to have run by itself: when, and all that it does each time, for nobody is asked then. */
export function Planned({s, spec, review}: {s: Schedule; spec?: Spec; /** The person looks at what the Task made before it is applied. */ review: boolean}) {
  const rows: [string, ReactNode][] = [[say('이름#열'), s.name], [say('언제'), [inWords(s.every), thenNext(s.every, s.next)].filter(Boolean).join(' ')],
    ...spec ? [['Task', <Specified spec={spec}/>] as [string, ReactNode]] : [[say('보낼 말'), withSecrets(s.body)], [say('모델#하나'), modelLabel(s.model.model, s.model.provider)]] as [string, ReactNode][]]
  return <><dl className="planned">{rows.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>
    <p className="dim">{!spec ? readsOnly : review ? say('차례마다 Task를 새로 만듭니다. 만든 것을 사람이 검토할 때까지 다음 차례는 건너뜁니다.')
      : say('차례마다 Task를 새로 만들어 {base}에 반영하고 origin에 push합니다.', {base: spec.base})}</p>
    {spec && <p className="dim">{say('차례마다 origin에 {base} 브랜치가 없으면 먼저 push합니다.', {base: spec.base})}</p>}</>
}
