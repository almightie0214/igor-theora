import { Fragment } from 'react'
import { useConnection } from './connection'
import { modelLabel, type Target } from './models'

/** Names models that answered, each with how it was reached and, where that is asked for, how hard it thought. */
export function useAnswers() {
  const connection = useConnection(), once = (words: string[]) => [...new Set(words)].filter(Boolean).join(', ')
  return (by: Target[], efforts = false) => [...new Set(by.map(m => modelLabel(m.model)))].map(name => {
    const same = by.filter(m => modelLabel(m.model) === name)
    return {name, how: [efforts && once(same.map(m => m.effort)), once(same.map(m => connection(m.provider)))].filter(Boolean).join(' · ')}
  })
}

export function Answered({by, efforts}: {by: Target[]; efforts?: boolean}) {
  return <>{useAnswers()(by, efforts).map(({name, how}, i) => <Fragment key={name}>{i > 0 && ', '}{name}{how && <>{' '}<span className="dim">{how}</span></>}</Fragment>)}</>
}
