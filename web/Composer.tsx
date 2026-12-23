import { useEffect, useRef, useState } from 'react'
import { conversationEndpoint, conversationPath, errorText, request, taskPath, type Project, type Task } from './api'
import { modeHelp, modes, type Mode, type Conversation, type View, type Waiting } from './conversation'
import { availableModel, ChatModel, useChatModels, type Target } from './ChatModel'
import { FolderPick } from './FolderPick'
import { IconButton } from './icons'
import { useComposerMenu } from './ComposerMenu'
import { send, useDesktop } from './Desktop'
import type { PanelChoice } from './ViewPicker'
import { FileChips } from './FileChips'
import { ImageViewer } from './ImageViewer'
import { Modal } from './Modal'
import { useRead } from './useRead'
import type { PanelComment } from './Code'
import { say } from './text'

/** Picks the folder a new conversation works in: a typed or pasted path, the system's folder dialog in the
 * Windows app (the folder list elsewhere), a recent project, or none. One press picks. */
function ProjectChooser({repo, projects, select, close}: {repo: string; projects: Project[]; select: (repo: string) => void; close: () => void}) {
  const app = useDesktop()
  const [path,setPath] = useState('')
  const [error,setError] = useState('')
  const [browsing,setBrowsing] = useState(false)
  const [waiting,setWaiting] = useState(false)
  useEffect(() => {
    const receive = (event: Event) => {
      const reply = (event as CustomEvent<{path: string; error?: string}>).detail
      setWaiting(false)
      if (reply.error) setError(reply.error)
      else if (reply.path) select(reply.path)
    }
    window.addEventListener('theora-folder', receive)
    return () => window.removeEventListener('theora-folder', receive)
  },[select])
  async function open(value: string) {
    setError('')
    try {select((await request<{path: string}>('/api/folders?path='+encodeURIComponent(value.trim()))).path)}
    catch (err) {setError(errorText(err))}
  }
  function browse() {
    setError('')
    if (app) {setWaiting(true); send('pick-folder '+repo)}
    else setBrowsing(!browsing)
  }
  return <Modal title={say('프로젝트')} close={close}><div className="project-list">
    <form className="project-path" onSubmit={e => {e.preventDefault(); if (path.trim()) void open(path)}}>
      <input aria-label={say('폴더 경로')} placeholder={say('폴더 경로를 입력하거나 붙여넣기')} autoFocus spellCheck={false} value={path} onChange={e => setPath(e.target.value)}/>
      <button className="btn" type="submit" disabled={!path.trim()}>{say('열기')}</button>
      <button className="btn" type="button" disabled={waiting} aria-expanded={app ? undefined : browsing} onClick={browse}>{say('찾아보기…')}</button>
    </form>
    {error && <div role="alert" className="input-error">{error}</div>}
    {browsing && <FolderPick repo={repo} pick={select}/>}
    <button className="project-pick" onClick={() => select('')}><b>{say('플레이그라운드')}</b> <small>{say('프로젝트 없이 이 대화만의 빈 폴더에서 시작')}</small></button>
    {projects.map(p => <button key={p.repo} className={'project-pick' + (p.repo === repo ? ' cur' : '')} onClick={() => select(p.repo)}><b>{p.name}</b> <small className="project-repo">{p.repo}</small></button>)}
  </div></Modal>
}

const pictures = ['image/png','image/jpeg','image/gif','image/webp']
const maxBytes = 10*1024*1024, maxText = 256*1024

/** Marks a drag that starts in the console. Only files dragged in from outside attach: a picture dragged within the
 * page (a thumbnail, the viewer) carries itself as a file, and dropping it here would attach a copy. */
export const pageDragType = 'application/x-theora-page'
const fromPage = (data: DataTransfer) => Array.from(data.types).includes(pageDragType)
interface Attachment {mime: string; url: string; name: string}
/** A file that goes as a file: a PDF, or text the server keeps as UTF-8. data is its base64. */
interface FileAttachment {name: string; data: string}
function read<T>(file: File, start: (reader: FileReader) => void, result: (reader: FileReader) => T): Promise<T> {
  return new Promise((resolve,reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(result(reader))
    reader.onerror = () => reject(new Error(say('{name} 읽기 실패', {name: file.name})))
    start(reader)
  })
}
/** Whether the bytes are text the server takes: UTF-8, or UTF-16 that starts with a byte order mark. */
function isText(bytes: Uint8Array) {
  const utf16 = bytes[0] === 0xff && bytes[1] === 0xfe ? 'utf-16le' : bytes[0] === 0xfe && bytes[1] === 0xff ? 'utf-16be' : ''
  if (utf16 && bytes.length % 2) return false
  try {return !new TextDecoder(utf16 || 'utf-8',{fatal:true}).decode(bytes).includes('\0')}
  catch {return false}
}
/** Reads a file to attach: one of the four picture types as a picture, anything else as a PDF or text. The server
 * decides the same way by content; checking here says so before the words are sent. */
async function attach(file: File): Promise<Attachment | FileAttachment> {
  if (file.size > maxBytes) throw new Error(say('{name} · 파일 하나는 10MiB까지 붙일 수 있습니다', {name: file.name}))
  if (pictures.includes(file.type)) return read(file,r => r.readAsDataURL(file),r => ({url:String(r.result),mime:file.type,name:file.name}))
  const bytes = await read(file,r => r.readAsArrayBuffer(file),r => new Uint8Array(r.result as ArrayBuffer))
  if (!bytes.length) throw new Error(say('{name} · 빈 파일은 붙일 수 없습니다', {name: file.name}))
  const pdf = String.fromCharCode(...bytes.subarray(0,5)) === '%PDF-'
  if (!pdf && !isText(bytes)) throw new Error(say('{name} · 이미지(PNG/JPEG/GIF/WebP), PDF, 텍스트 파일만 붙일 수 있습니다', {name: file.name}))
  // A notebook's size is judged by the server, which sends its cells without the pictures inside.
  if (!pdf && bytes.length > maxText && !/\.ipynb$/i.test(file.name)) throw new Error(say('{name} · 텍스트 파일은 256KiB까지 붙일 수 있습니다. 더 큰 파일은 프로젝트 폴더에 두고 경로를 알려 주세요', {name: file.name}))
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i,i+0x8000))
  return {name:file.name,data:btoa(binary)}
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
  const text = word.body.replace(/\s+/g,' ') + (word.images.length ? ' · '+say('이미지 {n}', {n: word.images.length}) : '') + (word.files.length ? ' · '+say('파일 {n}', {n: word.files.length}) : '')
  return <div className="wrow"><i className="dot neu s6 ring"/><span className="wt" title={word.body}>{text}</span>
    <span role="group" aria-label={say('전달 시점')}>{([['now',say('바로')],['later',say('끝나면')]] as const).map(([value,label]) =>
      <button key={value} className={'fchip'+(word.delivery === value ? ' cur' : '')} aria-pressed={word.delivery === value} disabled={busy}
        onClick={() => {if (word.delivery !== value) void change(value)}}>{label}</button>)}</span>
    <IconButton name="undo" label={say('거두기')} disabled={busy} onClick={() => void change('withdrawn')}/></div>
}
// What a comment chip says, and the form the next words carry it in (the server writes the same).
const commentLine = (c: PanelComment) => c.canvas ? say('캔버스 {name}', {name: c.canvas}) : c.path+':'+c.line+(c.deleted ? ' '+say('지운 줄') : '')
export function Composer({view,cli,project,projects,conversations,views,selectRepo,navigate,refresh,version,listVersion,comments=[],setComments,openComment}: {
  conversations: Conversation[]; views: PanelChoice[]
  view?: View; cli?: Task; comments?: PanelComment[]; setComments: (change: (list: PanelComment[]) => PanelComment[]) => void; openComment: (c: PanelComment) => void; version:number; listVersion:number; project: string; selectRepo: (repo:string) => void; projects: Project[]; navigate: (path: string) => void; refresh: () => void
}) {
  const [text,setText] = useState('')
  const [images,setImages] = useState<Attachment[]>([])
  const [files,setFiles] = useState<FileAttachment[]>([])
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const [reading,setReading] = useState(0)
  const [choosing,setChoosing] = useState(false)
  const repo = cli?.repo || project
  const menu = useComposerMenu({text, setText, repo, conversations, view, views, navigate})
  const branch = useRead<{branch:string}>(!view && repo ? '/api/projects/branch?repo='+encodeURIComponent(repo) : '',0)
  const [modeBusy,setModeBusy] = useState(false)
  const defaults = useRead<{mode:Mode;model:Target|null}>(view ? '' : '/api/conversations/defaults',version+listVersion)
  const [chosen,setChosen] = useState<Mode>()
  const mode = view?.mode || chosen || defaults?.data?.mode || 'default'
  const models = useChatModels(version)
  const [pick,setPick] = useState<Target>()
  const model = view ? view.model : availableModel(models?.data?.models,pick ?? defaults?.data?.model)
  const needsModel = !view && !model
  const input = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => {alive.current = false} },[])
  function select(value: string) {
    selectRepo(value); setChoosing(false); setError('')
  }
  async function attachments(list: File[]) {
    setReading(n => n+1)
    const results = await Promise.allSettled(list.map(async file => attach(file)))
    setReading(n => n-1)
    setError(results.flatMap(r => r.status === 'rejected' ? [errorText(r.reason)] : []).join('\n'))
    const added = results.flatMap(r => r.status === 'fulfilled' ? [r.value] : [])
    setImages(prev => [...prev,...added.filter((a): a is Attachment => 'url' in a)])
    setFiles(prev => [...prev,...added.filter((a): a is FileAttachment => 'data' in a)])
  }
  async function send(later = false) {
    if (needsModel || busy || modeBusy || !view && !chosen && !defaults?.data || reading || !text.trim() && !images.length && !files.length && !comments.length) return
    setBusy(true); setError('')
    const word = {text,images:images.map(i => ({mime:i.mime,data:i.url.slice(i.url.indexOf(',')+1)})),...files.length ? {files} : {}}
    try {
      if (view) await request(conversationEndpoint(view.id)+'/messages',{...word,...comments.length ? {comments} : {},later})
      else {
        const c = await request<Conversation>('/api/conversations',{repo,task:cli?.id || '',mode,model,...word})
        if (alive.current) navigate(cli ? taskPath(cli.id,c.id) : conversationPath(c.id))
      }
      // Comments added while the words were on their way stay for the next ones.
      setText(''); setImages([]); setFiles([]); if (view) setComments(list => list.filter(c => !comments.includes(c))); refresh()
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
  const filled = !!text.trim() || images.length > 0 || files.length > 0 || comments.length > 0
  // A touch keyboard's Enter is a line break; the buttons send.
  const touch = matchMedia('(pointer: coarse)').matches
  const sendLabel = working ? say('바로 전달') : say('보내기')
  const box = <>{!!view?.waiting.length && <div className="waiting" role="list" aria-label={say('전달 대기')}>
    {view.waiting.map(w => <div role="listitem" key={w.seq}><WaitingWord word={w} conversation={view.id} refresh={refresh} fail={setError}/></div>)}</div>}
    <div className="cbox" onDragOver={e => {e.preventDefault(); if (fromPage(e.dataTransfer)) e.dataTransfer.dropEffect = 'none'}}
      onDrop={e => {e.preventDefault(); if (!busy && !fromPage(e.dataTransfer)) void attachments(Array.from(e.dataTransfer.files))}}>
    {menu.list}
    {!!comments.length && <div className="cchips">{comments.map((c,i) => <span className="cchip" key={i}>
      <button className="go" title={(c.quote.trim() ? c.quote.trim()+'\n' : '')+c.text} onClick={() => openComment(c)}><code>{commentLine(c)}</code><span>· {c.text}</span></button>
      <IconButton name="close" label={say('댓글 빼기')} disabled={busy} onClick={() => setComments(list => list.filter((_,j) => j !== i))}/></span>)}</div>}
    {!!images.length && <ImageViewer images={images} remove={i => {if (!busy) setImages(images.filter((_,j) => j !== i))}}/>}
    {!!files.length && <FileChips files={files} remove={i => {if (!busy) setFiles(files.filter((_,j) => j !== i))}}/>}
    <textarea {...menu.input} aria-label={say('메시지')} disabled={busy} placeholder={view || cli ? say('메시지 · Task에 전할 말도 여기에') : say('설계, 질문, Task 등록')}
      value={text} onPaste={e => {if (e.clipboardData.files.length) {e.preventDefault(); void attachments(Array.from(e.clipboardData.files))}}}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || menu.handleKey(e)) return
        if (e.key === 'Enter' && !touch && !e.shiftKey) {e.preventDefault(); void send(working && (e.ctrlKey || e.metaKey))}
      }}/>
    <div className="row"><select aria-label={say('권한 모드')} title={modeHelp[mode]} value={mode} disabled={modeBusy || busy} onChange={e => void changeMode(e.target.value as Mode)}>
      {Object.entries(modes).map(([value,label]) => <option value={value} key={value}>{label}</option>)}</select>
      <ChatModel value={model} models={models?.data?.models || []} disabled={modeBusy || busy} save={value => void changeModel(value)}/>
      <input type="file" hidden multiple ref={input}
        onChange={e => {void attachments(Array.from(e.target.files || [])); e.target.value=''}}/>
      <IconButton name="clip" className="attach" label={say('파일 붙이기')} title={say('파일 붙이기 · 이미지, PDF, 텍스트')} onClick={() => {if (!busy) input.current?.click()}}/>
      {(working || view?.status === 'preparing') && <IconButton name="stop" label={say('응답 멈춤')} onClick={() => request(conversationEndpoint(view!.id)+'/interrupt',{}).then(refresh).catch(err => setError(errorText(err)))}/>}
      {working && filled && <IconButton name="later" label={say('끝나면 전달')} title={touch ? undefined : say('끝나면 전달')+' · '+(/Mac/.test(navigator.platform) ? '⌘' : 'Ctrl')+'+Enter'} onClick={() => void send(true)}/>}
      {(!working || filled) && <IconButton name="send" className="send" disabled={needsModel} label={sendLabel}
        title={touch ? undefined : sendLabel+' · Enter'+(working ? '' : ' · Shift+Enter '+say('줄바꿈#입력'))} onClick={() => void send()}/>}
    </div></div></>
  const projectLine = <><button className="ctx" aria-haspopup="dialog" disabled={!!cli} onClick={() => setChoosing(true)}>
    <b>{repo.split(/[\\/]/).pop() || say('플레이그라운드')}</b>{branch?.data?.branch && <><span>·</span><span>⎇ {branch.data.branch}</span></>}
    <span className="p">{repo || say('프로젝트 없이 이 대화만의 빈 폴더에서 시작')}</span></button>
    {choosing && <ProjectChooser repo={repo} projects={projects} select={select} close={() => setChoosing(false)}/>}</>
  return <div className={view ? 'ccol' : 'empty'}><div>{!view && <><h2>{cli ? say('{id}에 대해 물어보세요', {id: cli.id}) : say('무엇을 할까요?')}</h2>
    {cli && <p className="lead">{say('이 Task는 CLI로 등록해서 붙은 대화가 없습니다. 여기서 말하면 이 Task에 붙은 대화가 시작됩니다.')}</p>}</>}
    {box}{!view && projectLine}{models?.error && <div role="alert">{models.error}</div>}{!chosen && defaults?.error && <div role="alert">{defaults.error}</div>}{error && <div role="alert" className="input-error">{error}</div>}
  </div></div>
}
