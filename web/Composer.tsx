import { useEffect, useRef, useState } from 'react'
import { conversationEndpoint, conversationPath, errorText, request, taskPath, type Project, type Task } from './api'
import { modeHelp, modes, type Mode, type Conversation, type View, type Waiting } from './conversation'
import { ChatModel, effortFor, useChatModels, type Target } from './ChatModel'
import { FolderPick } from './FolderPick'
import { IconButton } from './icons'
import { ImageViewer } from './ImageViewer'
import { Modal } from './Modal'
import { useRead } from './useRead'
import type { PanelComment } from './Code'

const accepted = ['image/png','image/jpeg','image/gif','image/webp']

/** Marks a drag that starts in the console. Only files dragged in from outside attach: a picture dragged within the
 * page (a thumbnail, the viewer) carries itself as a file, and dropping it here would attach a copy. */
export const pageDragType = 'application/x-theora-page'
const fromPage = (data: DataTransfer) => Array.from(data.types).includes(pageDragType)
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
// What a comment chip says, and the form the next words carry it in (the server writes the same).
const commentLine = (c: PanelComment) => c.canvas ? '캔버스 '+c.canvas : c.path+':'+c.line+(c.deleted ? ' 지운 줄' : '')
export function Composer({view,cli,project,projects,selectRepo,navigate,refresh,version,listVersion,comments=[],setComments,openComment}: {
  view?: View; cli?: Task; comments?: PanelComment[]; setComments: (change: (list: PanelComment[]) => PanelComment[]) => void; openComment: (c: PanelComment) => void; version:number; listVersion:number; project: string; selectRepo: (repo:string) => void; projects: Project[]; navigate: (path: string) => void; refresh: () => void
}) {
  const [text,setText] = useState('')
  const [images,setImages] = useState<Attachment[]>([])
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const [reading,setReading] = useState(0)
  const [choosing,setChoosing] = useState(false)
  const repo = cli?.repo || project
  const branch = useRead<{branch:string}>(!view && repo ? '/api/projects/branch?repo='+encodeURIComponent(repo) : '',0)
  const [modeBusy,setModeBusy] = useState(false)
  const nextMode = useRead<{mode:Mode}>(view ? '' : '/api/conversations/next-mode',version+listVersion)
  const [chosen,setChosen] = useState<Mode>()
  const mode = view?.mode || chosen || nextMode?.data?.mode || 'default'
  const models = useChatModels(version)
  const [pick,setPick] = useState<Target>()
  const first = models?.data?.models[0]
  const model = view ? view.model : pick || models?.data?.default || (first && {provider:first.provider,model:first.model,effort:effortFor(first.efforts ?? [],'medium')})
  const input = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => {alive.current = false} },[])
  function select(value: string) {
    selectRepo(value); setChoosing(false); setError('')
  }
  async function attachments(files: File[]) {
    setReading(n => n+1)
    const results = await Promise.allSettled(files.map(async file => attach(file)))
    setReading(n => n-1)
    setError(results.flatMap(r => r.status === 'rejected' ? [String(r.reason)] : []).join('\n'))
    setImages(prev => [...prev,...results.flatMap(r => r.status === 'fulfilled' ? [r.value] : [])])
  }
  async function send(later = false) {
    if (busy || modeBusy || !view && !chosen && !nextMode?.data || reading || !text.trim() && !images.length && !comments.length) return
    setBusy(true); setError('')
    const word = {text,images:images.map(i => ({mime:i.mime,data:i.url.slice(i.url.indexOf(',')+1)}))}
    try {
      if (view) await request(conversationEndpoint(view.id)+'/messages',{...word,...comments.length ? {comments} : {},later})
      else {
        const c = await request<Conversation>('/api/conversations',{repo,task:cli?.id || '',mode,model,...word})
        if (alive.current) navigate(cli ? taskPath(cli.id,c.id) : conversationPath(c.id))
      }
      // Comments added while the words were on their way stay for the next ones.
      setText(''); setImages([]); if (view) setComments(list => list.filter(c => !comments.includes(c))); refresh()
    } catch (err) {setError(errorText(err))}
    finally {setBusy(false)}
  }
  async function changeMode(value: Mode) {
    if (!view) {setChosen(value); return}
    setModeBusy(true); setError('')
    try {await request(conversationEndpoint(view.id)+'/mode',{mode:value},undefined,'PUT'); refresh()}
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
  const working = view?.status === 'working' || view?.status === 'asking'
  const filled = !!text.trim() || images.length > 0 || comments.length > 0
  // A touch keyboard's Enter is a line break; the buttons send.
  const touch = matchMedia('(pointer: coarse)').matches
  const sendLabel = working ? '바로 전달' : '보내기'
  const box = <>{!!view?.waiting.length && <div className="waiting" role="list" aria-label="전달 대기">
    {view.waiting.map(w => <div role="listitem" key={w.seq}><WaitingWord word={w} conversation={view.id} refresh={refresh} fail={setError}/></div>)}</div>}
    <div className="cbox" onDragOver={e => {e.preventDefault(); if (fromPage(e.dataTransfer)) e.dataTransfer.dropEffect = 'none'}}
      onDrop={e => {e.preventDefault(); if (!busy && !fromPage(e.dataTransfer)) void attachments(Array.from(e.dataTransfer.files))}}>
    {!!comments.length && <div className="cchips">{comments.map((c,i) => <span className="cchip" key={i}>
      <button className="go" title={(c.quote.trim() ? c.quote.trim()+'\n' : '')+c.text} onClick={() => openComment(c)}><code>{commentLine(c)}</code><span>· {c.text}</span></button>
      <IconButton name="close" label="댓글 빼기" disabled={busy} onClick={() => setComments(list => list.filter((_,j) => j !== i))}/></span>)}</div>}
    {!!images.length && <ImageViewer images={images} remove={i => {if (!busy) setImages(images.filter((_,j) => j !== i))}}/>}
    <textarea aria-label="메시지" disabled={busy} placeholder={view || cli ? '메시지 · Task에 전할 말도 여기에' : '설계, 질문, Task 등록'}
      value={text} onChange={e => setText(e.target.value)} onPaste={e => {if (e.clipboardData.files.length) {e.preventDefault(); void attachments(Array.from(e.clipboardData.files))}}}
      onKeyDown={e => {if (e.key === 'Enter' && !touch && !e.shiftKey && !e.nativeEvent.isComposing && e.nativeEvent.keyCode !== 229) {e.preventDefault(); void send(working && (e.ctrlKey || e.metaKey))}}}/>
    <div className="row"><select aria-label="권한 모드" title={modeHelp[mode]} value={mode} disabled={modeBusy || busy} onChange={e => void changeMode(e.target.value as Mode)}>
      {Object.entries(modes).map(([value,label]) => <option value={value} key={value}>{label}</option>)}</select>
      <ChatModel value={model} models={models?.data?.models || []} disabled={modeBusy || busy} save={value => void changeModel(value)}/>
      <input type="file" hidden multiple accept={accepted.join(',')} ref={input}
        onChange={e => {void attachments(Array.from(e.target.files || [])); e.target.value=''}}/>
      <IconButton name="clip" className="attach" label="이미지 붙이기" onClick={() => {if (!busy) input.current?.click()}}/>
      {working && <IconButton name="stop" label="응답 멈춤" onClick={() => request(conversationEndpoint(view!.id)+'/interrupt',{}).then(refresh).catch(err => setError(errorText(err)))}/>}
      {working && filled && <IconButton name="later" label="끝나면 전달" title={touch ? undefined : '끝나면 전달 · '+(/Mac/.test(navigator.platform) ? '⌘' : 'Ctrl')+'+Enter'} onClick={() => void send(true)}/>}
      {(!working || filled) && <IconButton name="send" className="send" label={sendLabel}
        title={touch ? undefined : sendLabel+(working ? ' · Enter' : ' · Enter · Shift+Enter 줄바꿈')} onClick={() => void send()}/>}
    </div></div></>
  const projectLine = <><button className="ctx" aria-haspopup="dialog" disabled={!!cli} onClick={() => setChoosing(true)}>
    <b>{repo.split(/[\\/]/).pop() || '프로젝트 고르기'}</b>{branch?.data?.branch && <><span>·</span><span>⎇ {branch.data.branch}</span></>}<span className="p">{repo}</span></button>
    {choosing && <Modal title="프로젝트" close={() => setChoosing(false)}><div className="project-list">
      {projects.map(p => <button key={p.repo} onClick={() => select(p.repo)}>{p.name} <small>{p.repo}</small></button>)}
      <FolderPick repo={repo} pick={select}/></div></Modal>}</>
  return <div className={view ? 'ccol' : 'empty'}><div>{!view && <><h2>{cli ? cli.id+'에 대해 물어보세요' : '무엇을 할까요?'}</h2>
    {cli && <p className="lead">이 Task는 CLI로 등록해서 붙은 대화가 없습니다. 여기서 말하면 이 Task에 붙은 대화가 시작됩니다.</p>}</>}
    {box}{!view && projectLine}{!chosen && nextMode?.error && <div role="alert">{nextMode.error}</div>}{error && <div role="alert" className="input-error">{error}</div>}
  </div></div>
}
