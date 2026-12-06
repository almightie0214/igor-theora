import { useEffect, useRef, useState } from 'react'
import { conversationEndpoint, request, type Task } from './api'
import { taskDot, type Todo } from './conversation'
import { Icon } from './icons'

export function Picker({task,tasks,choose}: {task?: Task; tasks: Task[]; choose:(id:string) => void}) {
  const [show,setShow] = useState(false)
  useEffect(() => {
    if (!show) return
    const outside = (e: PointerEvent) => {if (!(e.target instanceof Element && e.target.closest('.task-picker'))) setShow(false)}
    const escape = (e: KeyboardEvent) => {if (e.key === 'Escape') setShow(false)}
    document.addEventListener('pointerdown',outside); document.addEventListener('keydown',escape)
    return () => {document.removeEventListener('pointerdown',outside); document.removeEventListener('keydown',escape)}
  },[show])
  return <div className="task-picker"><button className="tpick" aria-expanded={show} onClick={() => setShow(!show)}>
    {task && <><i className={'dot '+taskDot(task)}/><span className="id">{task.id}</span></>}<span className="tt">{task?.title || '할 일'}</span><Icon name="down"/></button>
    {show && <div className="menu on card">{[undefined,...tasks].map(t => <button key={t?.id || 'todos'} onClick={() => {setShow(false); choose(t?.id || '')}}>
      {t && <><i className={'dot '+taskDot(t)}/>{t.id} </>}{t?.title || '할 일'}</button>)}</div>}</div>
}

export function Todos({id,items,refresh,jump}: {id:string; items:Todo[]; refresh:()=>void; jump:(seq:number)=>void}) {
  const [draft,setDraft] = useState(items)
  const writing = useRef(false)
  const queued = useRef<Todo[] | null>(null)
  const unsaved = useRef(false)
  const [error,setError] = useState('')
  const [drag,setDrag] = useState<number>()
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
        if (snapshot.some(t => !t.body.trim())) {setError('할 일 본문을 입력하세요'); return}
        await request(conversationEndpoint(id)+'/todos',{items:snapshot},undefined,'PUT')
      }
      unsaved.current=false; refresh()
    } catch (err) {setError(String(err))}
    finally {writing.current=false}
  }
  function move(from:number,to:number) {
    if (to<0 || to>=draft.length || from === to) return
    const next = draft.slice()
    next.splice(to,0,next.splice(from,1)[0])
    void save(next)
    requestAnimationFrame(() => document.getElementById('todo-'+to)?.focus())
  }
  return <div className="pbody">{!draft.length && <div className="dim">할 일이 없습니다</div>}
    <ol className="todo-list">{draft.map((t,i) => <li key={i} id={'todo-'+i} tabIndex={0} draggable onDragStart={() => setDrag(i)}
      onDragOver={e => e.preventDefault()} onDrop={e => {e.preventDefault(); if (drag !== undefined) move(drag,i); setDrag(undefined)}} onDragEnd={() => setDrag(undefined)}
      onKeyDown={e => {if (e.altKey && ['ArrowUp','ArrowDown'].includes(e.key)) {e.preventDefault(); move(i,i+(e.key==='ArrowUp' ? -1 : 1))}}}>
      <label><input type="checkbox" aria-label={t.body+' 완료'} checked={t.status==='done'} onChange={() => save(draft.map((x,j) => i===j ? {...x,status:x.status==='done' ? 'todo' : 'done'} : x))}/>
        </label><input type="text" aria-label={'할 일 '+(i+1)} value={t.body} onChange={e => void save(draft.map((x,j) => i===j ? {...x,body:e.target.value} : x))}/>
      <select aria-label={'할 일 '+(i+1)+' 상태'} value={t.status} onChange={e => void save(draft.map((x,j) => i===j ? {...x,status:e.target.value as Todo['status']} : x))}>
        <option value="todo">할 일</option><option value="doing">하는 중</option><option value="done">끝</option></select>
      {t.source_seq != null && <button className="btn" onClick={() => jump(t.source_seq!)}>원문 {t.source_seq}</button>}</li>)}</ol>
    {error && <div role="alert">{error} <button className="btn" onClick={() => save(draft)}>다시 저장</button></div>}</div>
}
