import { useEffect, useRef, useState } from 'react'
import { conversationEndpoint, conversationPath, errorText, request, taskPath, type Project, type Task } from './api'
import { modes, type Mode, type Conversation, type View, type Waiting } from './conversation'
import { ChatModel, effortFor, useChatModels, type Target } from './ChatModel'
import { IconButton } from './icons'
import { useRead } from './useRead'

const accepted = ['image/png','image/jpeg','image/gif','image/webp']
interface Attachment {mime: string; url: string; name: string}
function attach(file: File): Promise<Attachment> {
  if (!accepted.includes(file.type)) throw new Error(file.name + ' · PNG/JPEG/GIF/WebP 이미지만 붙일 수 있습니다')
  if (file.size > 10*1024*1024) throw new Error(file.name + ' · 이미지 한 장은 10MiB까지 붙일 수 있습니다')
  return new Promise((resolve,reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve({url:String(reader.result),mime:file.type,name:file.name})
    reader.onerror = () => reject(new Error(file.name + ' 읽기 실패'))
    reader.readAsDataURL(file)
  })
}
// A waiting word: when it goes, or withdraw it. It leaves the list once delivered.
function WaitingWord({word,conversation,refresh,fail}: {word: Waiting; conversation: string; refresh: () => void; fail: (error: string) => void}) {
  const [busy,setBusy] = useState(false)
  async function change(delivery: string) {
    setBusy(true); fail('')
    try {await request(conversationEndpoint(conversation)+'/words/'+word.seq,{delivery},undefined,'PUT')}
    catch (err) {fail(errorText(err))}
    finally {setBusy(false); refresh()}
  }
  const text = word.body.replace(/\s+/g,' ') + (word.images.length ? ' · 이미지 '+word.images.length : '')
  return <div className="wrow"><i className="dot neu s6 ring"/><span className="wt" title={word.body}>{text}</span>
    <span role="group" aria-label="전달 시점">{([['now','바로'],['later','끝나면']] as const).map(([value,label]) =>
      <button key={value} className={'fchip'+(word.delivery === value ? ' cur' : '')} aria-pressed={word.delivery === value} disabled={busy}
        onClick={() => {if (word.delivery !== value) void change(value)}}>{label}</button>)}</span>
    <IconButton name="undo" label="거두기" disabled={busy} onClick={() => void change('withdrawn')}/></div>
}
export function Composer({view,cli,project,projects,selectRepo,navigate,refresh}: {
  view?: View; cli?: Task; project: string; selectRepo: (repo:string) => void; projects: Project[]; navigate: (path: string) => void; refresh: () => void
}) {
  const [text,setText] = useState('')
  const [images,setImages] = useState<Attachment[]>([])
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const [reading,setReading] = useState(0)
  const [choosing,setChoosing] = useState(false)
  const repo = cli?.repo || project
  const branch = useRead<{branch:string}>(!view && repo ? '/api/projects/branch?repo='+encodeURIComponent(repo) : '',0)
  const [path,setPath] = useState(repo)
  const [modeBusy,setModeBusy] = useState(false)
  const [defaultsVersion,setDefaultsVersion] = useState(0)
  const defaults = useRead<{mode:Mode}>(view ? '' : '/api/permissions',defaultsVersion)
  const [chosen,setChosen] = useState<Mode>()
  const mode = view?.mode || chosen || defaults?.data?.mode || 'default'
  const models = useChatModels()
  const [pick,setPick] = useState<Target>()
  const first = models?.data?.models[0]
  const model = view ? view.model : pick || models?.data?.default || (first && {provider:first.provider,model:first.model,effort:effortFor(first.efforts,'medium')})
  const input = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => {alive.current = false} },[])
  function select(value: string) {
    if (!value.trim()) return
    selectRepo(value.trim()); setChoosing(false); setError('')
  }
  async function attachments(files: File[]) {
    setReading(n => n+1)
    const results = await Promise.allSettled(files.map(async file => attach(file)))
    setReading(n => n-1)
    setError(results.flatMap(r => r.status === 'rejected' ? [String(r.reason)] : []).join('\n'))
    setImages(prev => [...prev,...results.flatMap(r => r.status === 'fulfilled' ? [r.value] : [])])
  }
  async function send(later = false) {
    if (busy || modeBusy || !view && !defaults?.data || reading || !text.trim() && !images.length) return
    setBusy(true); setError('')
    const word = {text,images:images.map(i => ({mime:i.mime,data:i.url.slice(i.url.indexOf(',')+1)}))}
    try {
      if (view) await request(conversationEndpoint(view.id)+'/messages',{...word,later})
      else {
        const c = await request<Conversation>('/api/conversations',{repo,task:cli?.id || '',mode:chosen || defaults?.data?.mode,model,...word})
        if (alive.current) navigate(cli ? taskPath(cli.id,c.id) : conversationPath(c.id))
      }
      setText(''); setImages([]); refresh()
    } catch (err) {setError(errorText(err)); if (!view) {setChosen(undefined); setDefaultsVersion(v => v+1)}}
    finally {setBusy(false)}
  }
  async function changeMode(value: Mode) {
    setModeBusy(true); setError('')
    try {await request((view ? conversationEndpoint(view.id) : '/api/conversations')+'/mode',{mode:value},undefined,'PUT'); setChosen(value); refresh()}
    catch (err) {setError(errorText(err))}
    finally {setModeBusy(false)}
  }
  async function changeModel(value: Target) {
    if (!view) {setPick(value); return}
    setModeBusy(true); setError('')
    try {await request(conversationEndpoint(view.id)+'/model',value,undefined,'PUT'); refresh()}
    catch (err) {setError(errorText(err))}
    finally {setModeBusy(false)}
  }
  const working = view?.status === 'working' || view?.status === 'permission'
  const filled = !!text.trim() || images.length > 0
  // A touch keyboard's Enter is a line break; the buttons send.
  const touch = matchMedia('(pointer: coarse)').matches
  const hint = working ? 'Enter 바로 전달 · Ctrl+Enter 끝나면 전달 · Shift+Enter 줄바꿈' :
    view ? 'Enter 보내기 · Shift+Enter 줄바꿈 · Task에 할 말이면 대화가 조율자에게 전함' :
    cli ? 'Enter 보내기 · Task에 할 말이면 대화가 조율자에게 전함' : 'Enter 보내기 · Shift+Enter 줄바꿈'
  const box = <>{!!view?.waiting.length && <div className="waiting" role="list" aria-label="전달 대기">
    {view.waiting.map(w => <div role="listitem" key={w.seq}><WaitingWord word={w} conversation={view.id} refresh={refresh} fail={setError}/></div>)}</div>}
    <div className="cbox" onDragOver={e => e.preventDefault()} onDrop={e => {e.preventDefault(); if (!busy) void attachments(Array.from(e.dataTransfer.files))}}>
    {!!images.length && <div className="thumbs">{images.map((img,i) => <span key={i}><img src={img.url} alt={img.name}/>
      <IconButton name="close" label={img.name+' 빼기'} onClick={() => {if (!busy) setImages(images.filter((_,j) => j !== i))}}/></span>)}</div>}
    <textarea aria-label="메시지" disabled={busy} placeholder={view ? '메시지 · Task에 전할 말도 여기에' : cli ? '예: p2가 왜 오래 걸려?' : '설계, 질문, Task 등록'}
      value={text} onChange={e => setText(e.target.value)} onPaste={e => {if (e.clipboardData.files.length) {e.preventDefault(); void attachments(Array.from(e.clipboardData.files))}}}
      onKeyDown={e => {if (e.key === 'Enter' && !touch && !e.shiftKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode !== 229) {e.preventDefault(); void send(working && (e.ctrlKey || e.metaKey))}}}/>
    <div className="row"><select aria-label="권한 모드" value={mode} disabled={modeBusy || busy} onChange={e => void changeMode(e.target.value as Mode)}>
      {Object.entries(modes).map(([value,label]) => <option value={value} key={value}>{label}</option>)}</select>
      <ChatModel value={model} models={models?.data?.models || []} disabled={modeBusy || busy} save={value => void changeModel(value)}/>
      <span className="hint" title={hint}>{hint}</span><input type="file" hidden multiple accept={accepted.join(',')} ref={input}
        onChange={e => {void attachments(Array.from(e.target.files || [])); e.target.value=''}}/>
      <IconButton name="clip" label="이미지 붙이기" onClick={() => {if (!busy) input.current?.click()}}/>
      {working && <IconButton name="stop" label="응답 멈춤" onClick={() => request(conversationEndpoint(view!.id)+'/interrupt',{}).then(refresh).catch(err => setError(errorText(err)))}/>}
      {working && filled && <IconButton name="later" label="끝나면 전달" onClick={() => void send(true)}/>}
      {(!working || filled) && <IconButton name="send" className="send" label={working ? '바로 전달' : '보내기'} onClick={() => void send()}/>}
    </div></div>{mode === 'auto' && <div className="dim">규칙에 없는 동작을 묻지 않고 실행합니다</div>}</>
  const projectLine = <><button className="ctx" aria-expanded={!cli && choosing} disabled={!!cli} onClick={() => {setPath(repo); setChoosing(!choosing)}}>
    <b>{repo.split(/[\\/]/).pop() || '프로젝트 고르기'}</b>{branch?.data?.branch && <><span>·</span><span>⎇ {branch.data.branch}</span></>}<span className="p">{repo}</span></button>
    {choosing && <div className="project-list card">{projects.map(p => <button key={p.repo} onClick={() => select(p.repo)}>{p.name} <small>{p.repo}</small></button>)}
      <label>경로 직접 입력 <input value={path} onChange={e => setPath(e.target.value)} onKeyDown={e => {if (e.key === 'Enter') select(path)}}/></label>
      <button className="btn" onClick={() => select(path)}>선택</button></div>}</>
  return <div className={view ? 'ccol' : 'empty'}><div>{!view && <><h2>{cli ? cli.id+'에 대해 물어보세요' : '무엇을 할까요?'}</h2>
    {cli && <p className="lead">이 Task는 CLI로 등록해서 붙은 대화가 없습니다. 여기서 말하면 이 Task에 붙은 대화가 시작됩니다.</p>}</>}
    {box}{!view && projectLine}{defaults?.error && <div role="alert">{defaults.error}</div>}{error && <div role="alert" className="input-error">{error}</div>}
  </div></div>
}
