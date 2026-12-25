import { useState, type CSSProperties } from 'react'
import { conversationEndpoint } from './api'
import type { ChangedFile } from './comparison'
import { say } from './text'

/** A picture before and after a change, beside each other or one over the other with an edge to draw across them. */
export function Pictures({conversation, range, file: {path, kind, sum}}: {conversation: string; range: string; file: ChangedFile}) {
  const [over, setOver] = useState(false), [cut, setCut] = useState(50)
  const from = (side: string) => conversationEndpoint(conversation) + '/raw?' + new URLSearchParams({range, path, side, sum})
  const was = <img src={from('before')} alt={say('앞')}/>, is = <img src={from('after')} alt={say('뒤')}/>
  if (kind) return <div className="imgd one">{kind === 'new' ? is : was}</div>
  return <div className="imgd">
    <div className="s-seg" role="group" aria-label={say('견주는 방법')}>{[[false, say('나란히')], [true, say('겹쳐서')]].map(([on, name]) =>
      <button type="button" key={String(name)} aria-pressed={over === on} onClick={() => setOver(!!on)}>{name}</button>)}</div>
    {over ? <div className="laid" style={{'--cut': cut + '%'} as CSSProperties}><div>{was}</div><div className="top">{is}</div>
      <input type="range" min="0" max="100" value={cut} aria-label={say('앞뒤 견주기')} onChange={e => setCut(Number(e.target.value))}/></div>
      : <div className="sides"><figure>{was}<figcaption>{say('앞')}</figcaption></figure><figure>{is}<figcaption>{say('뒤')}</figcaption></figure></div>}
  </div>
}
