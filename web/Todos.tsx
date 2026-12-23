import { useEffect, useRef, useState } from 'react'
import { Icon, IconButton } from './icons'
import { OrderHandle, reordered } from './SettingsControls'
import { conversationEndpoint, errorText, request } from './api'
import type { Todo } from './conversation'
import { oneLine } from './Secret'
import { say } from './text'
import { toast } from './Toast'

export function Todos({id,items,refresh,jump}: {id:string; items:Todo[]; refresh:()=>void; jump:(seq:number)=>void}) {
  const [draft,setDraft] = useState(items)
  const writing = useRef(false)
  const queued = useRef<Todo[] | null>(null)
  const unsaved = useRef(false)
  const [error,setError] = useState('')
  const [added,setAdded] = useState('')
  const latest = useRef(draft)
  latest.current=draft
  useEffect(() => {if (!unsaved.current) setDraft(items)},[items])
  async function save(next: Todo[]) {
    if (!id) return
    setDraft(next); setError(''); unsaved.current=true
    queued.current=next
    if (writing.current) return
    writing.current=true
    try {
      while (queued.current) {
        const snapshot=queued.current
        queued.current=null
        if (snapshot.some(t => !t.body.trim())) {setError(say('할 일 본문을 입력하세요')); return}
        await request(conversationEndpoint(id)+'/todos',{items:snapshot},undefined,'PUT')
      }
      unsaved.current=false; refresh()
    } catch (err) {setError(errorText(err))}
    finally {writing.current=false}
  }
  function move(from:number,to:number) {
    if (to<0 || to>=draft.length || from === to) return
    void save(reordered(draft,from,to))
  }
  function remove(i:number) {
    void save(draft.filter((_,j) => j!==i))
    toast(say('할 일을 지웠습니다'),() => save(latest.current.toSpliced(i,0,draft[i])))
  }
  return <div className="pbody">
    <ol className="todo-list">{draft.map((t,i) => <li key={i} data-order-row>
      <OrderHandle label={say('할 일 {n} 순서 변경', {n: i+1})} index={i} count={draft.length} move={move}/>
      <label><input type="checkbox" aria-label={say('{body} 완료', {body: oneLine(t.body)})} checked={t.status==='done'} onChange={() => save(draft.map((x,j) => i===j ? {...x,status:x.status==='done' ? 'todo' : 'done'} : x))}/>
        </label><input type="text" aria-label={say('할 일 {n}', {n: i+1})} value={t.body} onChange={e => void save(draft.map((x,j) => i===j ? {...x,body:e.target.value} : x))}/>
      <select aria-label={say('할 일 {n} 상태', {n: i+1})} value={t.status} onChange={e => void save(draft.map((x,j) => i===j ? {...x,status:e.target.value as Todo['status']} : x))}>
        <option value="todo">{say('할 일#상태')}</option><option value="doing">{say('하는 중')}</option><option value="done">{say('끝')}</option></select>
      {t.source_seq != null && <button className="btn" onClick={() => jump(t.source_seq!)}>{say('원문 {source_seq}', {source_seq: t.source_seq})}</button>}
      <IconButton name="trash" label={say('할 일 {n} 지우기', {n: i+1})} onClick={() => remove(i)}/></li>)}</ol>
    <div className="todo-new"><Icon name="plus"/><input value={added} placeholder={say('할 일 더하기')} aria-label={say('할 일 더하기')} onChange={e => setAdded(e.target.value)}
      onKeyDown={e => {
        if (e.key!=='Enter' || e.nativeEvent.isComposing || !added.trim()) return
        e.preventDefault()
        void save([...draft,{body:added.trim(),status:'todo'}])
        setAdded('')
      }}/></div>
    {error && <div role="alert">{error} <button className="btn" onClick={() => save(draft)}>{say('다시 저장')}</button></div>}</div>
}
