import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { conversationEndpoint, endReason, isRunning, isStopped, request, taskEndpoint, type Task } from './api'
import { taskDot, toolName, type Answer, type Item, type Pending, type ToolCall, type View } from './conversation'
import { timeOf, type Detail } from './detail'
import { Icon, IconButton } from './icons'
import { Markdown } from './Markdown'
import { OutputPath } from './progress'
import { Permission } from './Permission'
import { useRead } from './useRead'

export function Withdraw({task,id,refresh}: {task: string; id: number; refresh: () => void}) {
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  return <><button disabled={busy} className="btn" onClick={async () => {
    setBusy(true); setError('')
    try {await request(taskEndpoint(task)+'/messages/'+id,undefined,undefined,'DELETE'); refresh()}
    catch (err) {setError(String(err)); setBusy(false)}
  }}><Icon name="undo"/>거두기</button>{error && <span role="alert">{error}</span>}</>
}
function Tell({item,conversation,archived,changed,refresh}: {item:Item; conversation:string; archived:boolean; changed:string; refresh:()=>void}) {
  // Earlier pages stay in place while queued messages can still be delivered or withdrawn.
  const path = archived && !item.delivered_at && !item.withdrawn ? conversationEndpoint(conversation)+'?before='+(item.id+1)+'&limit=1' : ''
  const read = useRead<View>(path,changed)
  const tell = read?.data?.items.find(row => row.id === item.id) || item
  return <div className="tell"><Icon name="arrow"/><b>{tell.task}</b> 조율자에게 전함 · <i className={'dot neu s6 '+(tell.delivered_at ? '' : 'ring')}/>
    {tell.withdrawn ? '거둠' : tell.delivered_at ? timeOf(tell.delivered_at)+' 전해짐' : <>아직 전해지지 않음 · 조율자 다음 요청 때 들어감 <Withdraw task={tell.task!} id={tell.message_id!} refresh={refresh}/></>}
    {read?.error && <span role="alert">{read.error}</span>}</div>
}
// A word the assistant has not received yet: when it goes, or withdraw it.
function Waiting({item,conversation,refresh}: {item: Item; conversation: string; refresh: () => void}) {
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  if (item.delivery === 'withdrawn') return <div className="wait">거둠</div>
  async function change(delivery: string) {
    setBusy(true); setError('')
    try {await request(conversationEndpoint(conversation)+'/words/'+item.seq,{delivery},undefined,'PUT'); refresh()}
    catch (err) {setError(String(err))}
    finally {setBusy(false)}
  }
  return <div className="wait"><i className="dot neu s6 ring"/>전달 대기
    <span role="group" aria-label="전달 시점">{([['now','바로'],['later','끝나면']] as const).map(([value,label]) =>
      <button key={value} className={'fchip'+(item.delivery === value ? ' cur' : '')} aria-pressed={item.delivery === value} disabled={busy}
        onClick={() => {if (item.delivery !== value) void change(value)}}>{label}</button>)}</span>
    <IconButton name="undo" label="거두기" disabled={busy} onClick={() => void change('withdrawn')}/>
    {error && <span role="alert">{error}</span>}</div>
}
function Tools({calls}: {calls: ToolCall[]}) {
  const counts = new Map<string,number>()
  for (const c of calls) counts.set(toolName(c.name),(counts.get(toolName(c.name)) || 0)+1)
  const failed = (c: ToolCall) => !!c.exit_code || / · error:|사람이 멈춤|거부됨/.test(c.summary)
  return <details className="toolgroup"><summary className="toolsum"><Icon name="chev" className="chev"/>도구 {calls.length}번
    {Array.from(counts,([name,n]) => ' · '+name+' '+n)}{calls.some(failed) && <b className="failure"> · 오류</b>}</summary>
    {calls.map((c,i) => <div className="tool-call" key={i}><b>{toolName(c.name)}</b> <code>{c.summary.replace(/^\S+\s*/, '')}</code>
      {c.exit_code != null && !c.summary.includes('(종료 ') && <> · 종료 {c.exit_code}</>}
      {c.paths?.map((path,j) => <OutputPath key={j} path={path}/>)}</div>)}</details>
}
function taskStatus(t: Task) {
  if (isStopped(t)) return ['멈춤',t.stop_reason || endReason(t.end_reason),'회차 '+t.round].filter(Boolean).join(' · ')
  if (t.end_reason === 'passed') return '착륙 · 회차 '+t.round
  if (!isRunning(t)) return '대기'
  const stages: Record<string,string> = {feedback:'피드백 강화',new_session:'새 세션',split:'분할',stop:'멈춤'}
  return ['진행 중','회차 '+t.round, stages[t.intervention_stage || ''] || t.intervention_stage].filter(Boolean).join(' · ')
}
function Notice({item,task,open}: {item: Item; task?: Task; open: (id:string) => void}) {
  const detail = useRead<Detail>(task ? taskEndpoint(task.id) : '', task?.last_event_at || 0)
  const landing = item.text?.startsWith(task?.id+' 착륙') && detail?.data?.landing
  const failed = detail?.data?.rounds.findLast(r => r.verdict?.Checks?.some(c => c.failure_keys?.length))
  const keys = failed?.verdict?.Checks?.flatMap(c => c.failure_keys || [])
  const summary = landing ? [task?.id+' 착륙',landing.base_branch+' '+landing.commit_hash.slice(0,7),landing.push_result,'회차 '+landing.round].join(' · ') : item.text
  return <details className="notice"><summary><i className={'dot '+(landing ? 'ok' : task ? taskDot(task) : 'neu')}/> {summary} · {timeOf(item.recorded_at)}</summary>
    <div>{item.text}{landing && ' · '+landing.worktree_action}</div>
    {!!keys?.length && <div>마지막 실패 키 · {Array.from(new Set(keys)).join(' · ')}</div>}
    {task && <button className="btn" onClick={() => open(task.id)}>패널에서 보기</button>}</details>
}
function day(at: string) {
  const date = new Date(at), today = new Date(), yesterday = new Date()
  yesterday.setDate(today.getDate()-1)
  return date.toDateString() === today.toDateString() ? '오늘' : date.toDateString() === yesterday.toDateString() ? '어제' : date.toLocaleDateString('ko-KR')
}
const decisions: Record<string,string> = {allow_once:'이번만 허용됨',deny:'거부됨',rule:'규칙으로 허용됨',canceled:'취소됨'}

export function Chat({view,tasks,current,open,stream,refresh,anchor}: {
  view: View; tasks: Task[]; current: string; open: (id:string) => void; stream: string; refresh: () => void; anchor: string
}) {
  const [older,setOlder] = useState<Item[]>([])
  const [end,setEnd] = useState(false)
  const [error,setError] = useState('')
  const chat = useRef<HTMLDivElement>(null)
  const bottom = useRef(true)
  const loading = useRef(false)
  const position = useRef<{id:number; top:number} | undefined>(undefined)
  const abort = useRef(new AbortController())
  useEffect(() => () => abort.current.abort(),[])
  const items = [...older.filter(i => i.id < (view.items[0]?.id ?? Infinity)),...view.items]
  const asks = new Map<string,Pending>()
  const answers = new Set<string>()
  for (const {data} of items) {
    if (data && 'tool' in data) asks.set(data.id,data)
    else if (data && 'decision' in data) answers.add(data.id)
  }
  const lastPage = useRef(view.items)
  useLayoutEffect(() => {
    const first = view.items[0]?.id
    if (first && lastPage.current !== view.items) {
      const shifted = lastPage.current.filter(it => it.id < first)
      // A disjoint snapshot follows a large replay. Its before cursor can recover the gap.
      if (shifted.length === lastPage.current.length) { setOlder([]); setEnd(false) }
      else if (shifted.length) setOlder(prev => [...prev,...shifted])
    }
    lastPage.current = view.items
  },[view.items])
  const more = !end && (older.length > 0 || view.items.length >= 50)
  async function previous() {
    if (!more || loading.current || !items.length) return
    loading.current = true
    try {
      const before = items[0].id
      const page = await request<View>(conversationEndpoint(view.id)+'?before='+before,undefined,abort.current.signal)
      const node = document.getElementById('item-'+before)
      if (node) position.current = {id:before,top:node.getBoundingClientRect().top}
      setOlder(prev => [...page.items,...prev]); setEnd(page.items.length < 50); setError('')
    } catch (err) { if (!abort.current.signal.aborted) setError(String(err)) }
    finally { loading.current = false }
  }
  useLayoutEffect(() => {
    const box = chat.current, mark = position.current
    if (!box) return
    if (mark) {
      const node = document.getElementById('item-'+mark.id)
      if (node) box.scrollTop += node.getBoundingClientRect().top - mark.top
      position.current = undefined
    } else if (bottom.current) box.scrollTop = box.scrollHeight
  },[view,stream,older])
  const jumped = useRef('')
  useEffect(() => {
    if (!/^#word-\d+$/.test(anchor)) { jumped.current=''; return }
    if (jumped.current === anchor) return
    const node = document.getElementById(anchor.slice(1))
    if (node) {node.scrollIntoView({block:'center'}); bottom.current=false; jumped.current=anchor}
    else if (more && !error) void previous()
  },[anchor,view,older,end,error])
  function content(it: Item) {
    const t = tasks.find(t => t.id === it.task)
    switch (it.kind) {
      case 'human': return <><div className={'msg me'+(it.delivery === 'withdrawn' ? ' withdrawn' : '')} id={'word-'+it.seq}><div>{it.text}
        {it.images?.map(url => <a key={url} href={url} target="_blank" rel="noopener noreferrer"><img className="attached" src={url} alt="붙인 이미지"/></a>)}</div></div>
        {it.delivery && it.delivery !== 'delivered' && <Waiting item={it} conversation={view.id} refresh={refresh}/>}</>
      case 'assistant': return <div className="msg"><Markdown text={it.text || ''}/></div>
      case 'tools': return <Tools calls={it.calls || []}/>
      case 'task': return <button className="tline" onClick={() => open(it.task!)} aria-current={current === it.task || undefined} title={t ? t.title+' · '+taskStatus(t) : it.task}>
        <i className={'dot '+(t ? taskDot(t) : 'ring neu')}/><b>{it.task}</b><span className="tt">{t?.title}</span>
        <span className="st">{t && taskStatus(t)}</span><time className="when">{timeOf(t?.ended_at || it.recorded_at)}</time><Icon name="panel"/></button>
      case 'tell': return <Tell item={it} conversation={view.id} archived={it.id < view.items[0].id} changed={t?.last_event_at || view.active_at} refresh={refresh}/>
      case 'notice': return <Notice item={it} task={tasks.find(t => it.text?.startsWith(t.id+' '))} open={open}/>
      case 'permission': {
        if (it.data && 'decision' in it.data) {
          const a: Answer = it.data, p = asks.get(a.id)
          return <div className="permission-line">{p ? <>{toolName(p.tool)} <code>{p.target}</code></> : it.text} · {decisions[a.decision] || a.decision} {timeOf(it.recorded_at)} {a.reason}</div>
        }
        if (view.pending && it.data?.id === view.pending.id) return <Permission key={view.pending.id} p={view.pending} conversation={view.id} repo={view.repo} mode={view.mode} refresh={refresh}/>
        if (answers.has(it.data?.id || '')) return null
        return <div className="permission-line">{it.text} · {timeOf(it.recorded_at)}</div>
      }
      default: return <div>{it.text}</div>
    }
  }
  return <div className="chat" ref={chat} onScroll={() => {const box = chat.current!; bottom.current=box.scrollHeight-box.clientHeight-box.scrollTop < 24; if (box.scrollTop < 48) void previous()}}>
    <div>{error && <button className="btn" onClick={previous}>{error} · 다시 읽기</button>}
    {items.map((it,i) => <div key={it.id} id={'item-'+it.id}>{(!i || day(it.recorded_at) !== day(items[i-1].recorded_at)) && <div className="dayl">{day(it.recorded_at)}</div>}{content(it)}</div>)}
    {stream ? <div className="msg"><Markdown text={stream}/></div> : view.status === 'working' && <div className="working"><i className="dot run pulse"/>작업 중</div>}
    {view.pending && !asks.has(view.pending.id) && <Permission key={view.pending.id} p={view.pending} conversation={view.id} repo={view.repo} mode={view.mode} refresh={refresh}/>}
    </div></div>
}
