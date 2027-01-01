import { useContext, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { DraftArea } from './DraftArea'
import { Icon, IconButton } from './icons'
import { OrderHandle, reordered } from './SettingsControls'
import { conversationEndpoint, errorText, request } from './api'
import type { Todo } from './conversation'
import { useEscape } from './menu'
import { Leads } from './open'
import { openUnder, type Line } from './PointMenu'
import { oneLine, withSecrets } from './Secret'
import { say } from './text'
import './todos.css'
import { toast } from './Toast'

const isOpen = (t: Todo) => t.status!=='done' && !!t.body.trim()
/** Enter ends the words, and with Shift breaks the line. Until a letter is put together it belongs to the keyboard. */
const ends = (e: KeyboardEvent) => e.key==='Enter' && !e.shiftKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode!==229

export function Todos({id,items,refresh,jump}: {id:string; items:Todo[]; refresh:()=>void; jump:(seq:number)=>void;}) {
  const {write} = useContext(Leads)
  const [draft,setDraft] = useState(items)
  const writing = useRef(false)
  const queued = useRef<Todo[] | null>(null)
  const unsaved = useRef(false)
  const [error,setError] = useState('')
  const [added,setAdded] = useState('')
  // The bodies of those to do as Tasks, while the person picks them.
  const [picked,setPicked] = useState<string[]>()
  useEscape(!!picked,() => setPicked(undefined))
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
  function change(i:number,to:Partial<Todo>) {
    const list=latest.current
    if (list[i]) void save(list.with(i,{...list[i],...to}))
  }
  function remove(i:number) {
    const gone=latest.current[i]
    if (!gone) return
    void save(latest.current.toSpliced(i,1))
    toast(say('할 일을 지웠습니다'),() => save(latest.current.toSpliced(i,0,gone)))
  }
  function menu(pressed:Element,t:Todo,i:number) {
    // The assistant may have changed the list by the time a line is taken.
    const at = () => latest.current[i]?.body===t.body ? i : latest.current.findIndex(now => now.body===t.body)
    const state = (status:Todo['status'],name:string): Line => ({name,chosen:t.status===status,run:() => change(at(),{status})})
    openUnder(pressed,oneLine(t.body) || say('할 일 {n}',{n:i+1}),[
      [state('todo',say('할 일#상태')),state('doing',say('하는 중')),state('done',say('끝'))],
      [...id && isOpen(t) ? [{name:say('Task로 돌리기…'),icon:'play',run:() => setPicked([t.body])} satisfies Line] : [],
        ...t.source_seq != null ? [{name:say('원문 {source_seq}',{source_seq:t.source_seq}),icon:'comment',run:() => jump(t.source_seq!)} satisfies Line] : []],
      [{name:say('지우기'),icon:'trash',run:() => remove(at())}]])
  }
  const doing = (t:Todo) => t.status==='doing' && <small><i className="dot run s6"/>{say('하는 중')}</small>
  if (picked) {
    const chosen = draft.filter(t => isOpen(t) && picked.includes(t.body)).map(t => t.body)
    return <div className="pbody todos">
      <ol className="todo-list">{draft.map((t,i) => <li key={i}><label className="todo-row"><input type="checkbox" autoFocus={t.body===picked[0]} disabled={!isOpen(t)} checked={chosen.includes(t.body)}
        onChange={e => setPicked(e.target.checked ? [...picked,t.body] : picked.filter(body => body!==t.body))}/><span className="todo-words"><span className="mirror">{withSecrets(t.body)}</span>{doing(t)}</span></label></li>)}</ol>
      <div className="todo-pick"><b>{say('{n}개 골랐습니다',{n:chosen.length})}</b>
        {chosen.length>0 && <button type="button" className="btn primary" onClick={() => {setPicked(undefined); write(say('할 일 가운데 다음을 저마다 Task로 등록해 줘:')+'\n'+chosen.map(body => '- '+body).join('\n'))}}>{say('Task로 돌리기({n}개)',{n:chosen.length})}</button>}
        <IconButton name="close" label={say('고르기 끝내기')} title={say('고르기 끝내기')+' · Esc'} onClick={() => setPicked(undefined)}/></div></div>
  }
  return <div className="pbody todos">
    <ol className="todo-list">{draft.map((t,i) => <li key={i} className="todo-row" data-order-row>
      <OrderHandle label={say('할 일 {n} 순서 변경', {n: i+1})} index={i} count={draft.length} move={move}/>
      <label><input type="checkbox" aria-label={say('{body} 완료', {body: oneLine(t.body)})} checked={t.status==='done'} onChange={e => change(i,{status:e.target.checked ? 'done' : 'todo'})}/></label>
      <div className="todo-words"><DraftArea rows={1} aria-label={say('할 일 {n}', {n: i+1})} enterKeyHint="done" value={t.body} onChange={e => change(i,{body:e.target.value})}
        onKeyDown={e => {if (ends(e)) {e.preventDefault(); e.currentTarget.blur()}}}/>{doing(t)}</div>
      <IconButton name="more" label={say('할 일 {n} 메뉴', {n: i+1})} aria-haspopup="menu" onClick={e => menu(e.currentTarget,t,i)}/></li>)}</ol>
    <label className="todo-row todo-new"><Icon name="plus"/><DraftArea rows={1} enterKeyHint="done" value={added} placeholder={say('할 일 더하기')} aria-label={say('할 일 더하기')} onChange={e => setAdded(e.target.value)}
      onKeyDown={e => {
        if (!ends(e)) return
        e.preventDefault()
        if (!added.trim()) return
        void save([...draft,{body:added.trim(),status:'todo'}])
        setAdded('')
      }}/></label>
    {error && <div role="alert">{error} <button className="btn" onClick={() => save(draft)}>{say('다시 저장')}</button></div>}</div>
}
