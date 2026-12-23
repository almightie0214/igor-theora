import { ConfirmAction } from './Modal'
import { say } from './text'
import { toastFailure } from './Toast'

export interface Named { id: string; title: string }

/** Asks before these go for good, naming what goes. */
export const Erase = ({items, erase, close}: {items: Named[]; erase: () => Promise<unknown>; close: () => void}) =>
  <ConfirmAction action="delete" title={say('{n}개를 지울까요?', {n: items.length})} close={close} confirm={() => void erase().catch(toastFailure)} description={<>
    <ul className="goes">{items.slice(0, 6).map(i => <li key={i.id}>{i.title || i.id}</li>)}{items.length > 6 && <li>{say('외 {n}', {n: items.length - 6})}</li>}</ul>
    {say('보관한 파일까지 지웁니다. 되돌릴 수 없습니다.')}</>}/>
