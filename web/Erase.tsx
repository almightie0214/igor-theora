import { ConfirmAction } from './Modal'
import { say } from './text'
import { toastFailure } from './Toast'

export interface Named { id: string; title: string }

/** Asks before these go for good, naming what goes. */
export const Erase = ({items, changes = 0, erase, close}: {items: Named[]; /** Files that were not committed and are kept only there. */ changes?: number; erase: () => Promise<unknown>; close: () => void}) =>
  <ConfirmAction action="delete" title={say('{n}개를 지울까요?', {n: items.length})} close={close} confirm={() => void erase().catch(toastFailure)} description={<>
    <ul className="goes">{items.slice(0, 6).map(i => <li key={i.id}>{i.title || i.id}</li>)}{items.length > 6 && <li>{say('외 {n}', {n: items.length - 6})}</li>}</ul>
    {changes > 0 && <p>{say('커밋하지 않은 변경 파일 {n}개도 사라집니다.', {n: changes})}</p>}
    {say('보관한 파일까지 지웁니다. 되돌릴 수 없습니다.')}</>}/>
