import { lazy, Suspense, useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent } from 'react'
import { keyFor, keyName, tip, useActions, useOffers, type ActionId } from './actions'
import { conversationEndpoint, conversationPath, errorText, request, taskPath, type AccountList, type Project, type Task } from './api'
import { modeHelp, modes, type Mode, type Conversation, type Pending, type View, type Waiting } from './conversation'
import { availableModel, ChatModel, useChatModels, type Target } from './ChatModel'
import { FolderPick } from './FolderPick'
import { Icon, IconButton, type Shape } from './icons'
import { useComposerMenu } from './ComposerMenu'
import { send, useDesktop } from './Desktop'
import { FileChips, TextWindow } from './FileChips'
import { ImageViewer } from './ImageViewer'
import { Modal } from './Modal'
import { useRead } from './useRead'
import type { CardPanelProps } from './Chat'
import type { PanelComment } from './Code'
import { Permission } from './Permission'
import { QuestionCard } from './Question'
import { hasWords, type Draft, type DraftFile } from './draft'
import { Pick } from './Pick'
import { usePreferences, type Preferences } from './preferences'
import { ChoiceList } from './SearchList'
import { selectedWords } from './selection'
import { say } from './text'
import { WordBox } from './WordBox'

const PastWords = lazy(() => import('./PastWords'))
const Allowed = lazy(() => import('./Allowed'))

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

const maxBytes = 10*1024*1024
// The server names a stored picture after what it is.
const isPicture = (f: DraftFile) => /\.(png|jpg|gif|webp)$/.test(f.stored)

/** Marks a drag that starts in the console. Only files dragged in from outside attach: a picture dragged within the
 * page (a thumbnail, the viewer) carries itself as a file, and dropping it here would attach a copy. */
export const pageDragType = 'application/x-theora-page'
const fromPage = (data: DataTransfer) => Array.from(data.types).includes(pageDragType)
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
const commentLine = (c: PanelComment) => c.canvas ? say('캔버스 {name}', {name: c.canvas}) : c.path ? c.path+':'+c.line+(c.deleted ? ' '+say('지운 줄') : '')
  : c.text ? say('댓글') : say('인용')
const commentWords = (c: PanelComment) => [c.quote.trim(),c.text].filter(Boolean).join('\n\n')
/** What the empty box says: what can be done now, or one more thing to know after every word sent. */
function hint(send: Preferences['send'], view?: View, ask?: Pending | null) {
  const key = (id: ActionId) => keyName(keyFor(id, send)!)
  if (ask) return ask.kind === 'permission' ? say('숫자로 고르기 · Enter 보내기 · Esc 거부 이유 적기')
    : ask.questions!.length > 1 ? say('숫자로 고르기 · Enter 다음 · Tab 다음 질문') : say('숫자로 고르기 · Enter 보내기')
  if (view && isWorking(view)) return say('{now} 바로 전달 · {later} 끝나면 전달 · Esc 멈춤', {now: key('send'), later: key('later')})
  const tips = [
    say('메시지 · Task에 전할 말도 여기에'),
    say('@로 파일을, /로 스킬과 동작을 부릅니다'),
    say('↑ 지난 말 · {key} 지난 말 찾기', {key: key('past')}),
    say('{key}으로 권한 모드를 바꿉니다', {key: key('mode')}),
    say('대화의 글을 긁으면 인용하거나 댓글을 달 수 있습니다'),
    say('{key}로 쓰던 글을 치워 두고 다른 말을 먼저 할 수 있습니다', {key: key('aside')}),
    say('{key} 단축키 모두 보기', {key: key('keys')}),
  ]
  return view ? tips[(view.words?.length || 0) % tips.length] : say('설계, 질문, Task 등록')
}
const isWorking = (view?: View) => view?.status === 'working' || view?.status === 'asking'
const modeIcons: Record<Mode, Shape> = {default: 'shield', auto: 'fast', full: 'alert'}
// A paste over either goes beside the words as a file: it would bury what the person says about it.
const longLines = 20, longLetters = 2000

export function Composer({view,cli,project,projects,conversations,accounts,selectRepo,navigate,refresh,version,listVersion,draft,openComment,setCard,openCard}: CardPanelProps & {
  conversations: Conversation[]; accounts?: AccountList
  view?: View; cli?: Task; draft: Draft; openComment: (c: PanelComment) => void; version:number; listVersion:number; project: string; selectRepo: (repo:string) => void; projects: Project[]; navigate: (path: string) => void; refresh: () => void
}) {
  const {words, stash, error: draftError} = useSyncExternalStore(draft.subscribe,draft.read)
  const {text,files,comments} = words
  const filled = hasWords(words)
  const images = files.filter(isPicture), papers = files.filter(f => !isPicture(f))
  const {send: sendKey} = usePreferences()
  const [error,setError] = useState('')
  const [busy,setBusy] = useState(false)
  const [reading,setReading] = useState(0)
  const [choosing,setChoosing] = useState(false)
  const [wide,setWide] = useState(false)
  const [modesOpen,setModesOpen] = useState(false)
  const [finding,setFinding] = useState(false)
  const [allowed,setAllowed] = useState(false)
  const [quoted,setQuoted] = useState<PanelComment>()
  // The card folded to one line. The next one comes open.
  const [folded,setFolded] = useState('')
  const repo = cli?.repo || project
  const menu = useComposerMenu({text, setText: draft.type, repo, conversations, view})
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
  // The words are saved when the person leaves the box, and read again when they come back: another device may have changed them.
  useEffect(() => {
    const look = () => document.hidden ? draft.save() : draft.load()
    draft.load()
    document.addEventListener('visibilitychange',look)
    return () => {document.removeEventListener('visibilitychange',look); draft.save()}
  },[draft])
  function select(value: string) {
    selectRepo(value); setChoosing(false); setError('')
  }
  async function attachments(list: File[]) {
    setReading(n => n+1)
    // The server refuses a larger file by breaking the upload off, and the browser would show only that.
    const results = await Promise.allSettled(list.map(async file => {
      if (file.size > maxBytes) throw new Error(say('{name} · 파일 하나는 10MiB까지 붙일 수 있습니다', {name: file.name}))
      return draft.attach(file)
    }))
    setReading(n => n-1)
    setError(results.flatMap(r => r.status === 'rejected' ? [errorText(r.reason)] : []).join('\n'))
    draft.change({files: [...draft.read().words.files,...results.flatMap(r => r.status === 'fulfilled' ? [r.value] : [])]})
  }
  function attachWords(pasted: string) {
    const n = pasted.trimEnd().split(/\r\n?|\n/).length
    if (n <= longLines && pasted.length <= longLetters) return false
    void attachments([new File([pasted], say('붙여 넣은 글 {n}줄', {n}))])
    return true
  }
  const remove = (file: DraftFile) => {if (!busy) draft.change({files: files.filter(f => f !== file)})}
  async function send(later = false) {
    if (needsModel || busy || modeBusy || !view && !chosen && !defaults?.data || reading || !filled) return
    setBusy(true); setError('')
    try {
      await draft.send(async ({text,files,comments}) => {
        if (view) return request(conversationEndpoint(view.id)+'/messages',{text,files,...comments.length ? {comments} : {},later})
        const c = await request<Conversation>('/api/conversations',{repo,task:cli?.id || '',mode,model,text,files})
        if (alive.current) navigate(cli ? taskPath(cli.id,c.id) : conversationPath(c.id))
      })
      setWide(false)
      refresh()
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
  const working = isWorking(view)
  const stoppable = working || view?.status === 'preparing'
  const stop = () => {request(conversationEndpoint(view!.id)+'/interrupt',{}).then(refresh).catch(err => setError(errorText(err)))}
  const field = menu.input.ref
  // What was over the page goes first, and gives the focus back to where it came from.
  const back = () => requestAnimationFrame(() => field.current?.focus())
  // What the arrows show of the words sent here; anything typed ends it.
  const shown = useRef<number>(null)
  function recall(step: -1 | 1) {
    if (shown.current === null && (text || step > 0) || !view) return false
    const sent = [...view.items,...view.sent].flatMap(it => it.kind === 'human' && it.text ? [it.text] : [])
    const at = Math.max(0,(shown.current ?? sent.length) + step)
    if (!sent.length) return false
    shown.current = at < sent.length ? at : null
    draft.change({text: sent[at] || ''})
    return true
  }
  const locked = modeBusy || busy
  const modeNames = Object.keys(modes) as Mode[]
  useActions({
    box: () => field.current?.focus(), stop: stoppable && stop, wide: () => {setWide(!wide); back()},
    quote: !!view && !busy && (() => {
      const quote = selectedWords()
      if (!quote) return
      draft.change({comments: [...draft.comments(),{path:'',line:0,turn:'',quote,text:''}]})
      getSelection()?.removeAllRanges()
      back()
    }),
    past: () => setFinding(true), aside: filled && !busy && draft.putAside,
    mode: !locked && (() => void changeMode(modeNames[(modeNames.indexOf(mode) + 1) % modeNames.length])),
  })
  useOffers(() => locked ? [] : modeNames.map(m => ({id: 'mode:' + m, icon: modeIcons[m], name: say('권한 모드: {name}', {name: modes[m]}), run: () => void changeMode(m)})))
  // A touch keyboard's Enter is a line break; the buttons send.
  const touch = matchMedia('(pointer: coarse)').matches
  // Opening a conversation leaves the person ready to type. A touch keyboard would cover what they came to read.
  useEffect(() => {
    const at = document.activeElement
    if (!touch && (!at || at === document.body || at.closest('.side'))) field.current?.focus({preventScroll: true})
  },[touch,field])
  function type(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || menu.handleKey(e)) return
    const ctrl = e.ctrlKey || e.metaKey
    if (e.key === 'Enter' && !touch) {
      const goes = sendKey === 'enter' ? !e.shiftKey && (ctrl ? 'later' : 'now') : ctrl && (e.shiftKey ? 'later' : 'now')
      if (goes) {e.preventDefault(); void send(working && goes === 'later')}
    } else if ((e.key === 'ArrowUp' || e.key === 'ArrowDown') && !e.altKey && !ctrl && !e.shiftKey && recall(e.key === 'ArrowUp' ? -1 : 1)) e.preventDefault()
  }
  const label = (name: string, id: ActionId) => touch ? undefined : tip(name,id,keyFor(id,sendKey))
  const sendLabel = working ? say('바로 전달') : say('보내기')
  const wideLabel = wide ? say('입력창 되돌리기') : say('입력창 넓히기')
  const ask = view?.pending
  const card = view && ask && {p: ask, conversation: view.id, refresh, setCard, openCard, back: () => {if (!touch) back()},
    folded: ask.id === folded, fold: () => {setFolded(ask.id === folded ? '' : ask.id); if (!touch) back()}}
  const box = <>{card && (ask.kind === 'question' ? <QuestionCard key={ask.id} {...card}/> : <Permission key={ask.id} {...card} repo={view.repo} mode={view.mode}/>)}
    {stash.map(aside => <div className="stashrow" key={aside.id}>
      <button type="button" className="go" title={[say('누르면 입력창으로 돌아옵니다'),aside.text.slice(0,300)].filter(Boolean).join('\n')} disabled={busy} onClick={() => {draft.takeBack(aside); back()}}>
        <Icon name={aside.erased ? 'undo' : 'stash'}/><b>{aside.erased ? say('지운 글') : say('치워 둔 글')}</b>
        <span>{aside.text.replace(/\s+/g,' ') || say('붙인 것 {n}개', {n: aside.files.length + aside.comments.length})}</span></button>
      <IconButton name="trash" label={say('지우기')} disabled={busy} onClick={() => draft.drop(aside)}/></div>)}
    {!!view?.waiting.length && <div className="waiting" role="list" aria-label={say('전달 대기')}>
    {view.waiting.map(w => <div role="listitem" key={w.seq}><WaitingWord word={w} conversation={view.id} refresh={refresh} fail={setError}/></div>)}</div>}
    <div className="cbox" onDragOver={e => {e.preventDefault(); if (fromPage(e.dataTransfer)) e.dataTransfer.dropEffect = 'none'}}
      onDrop={e => {e.preventDefault(); if (!busy && !fromPage(e.dataTransfer)) void attachments(Array.from(e.dataTransfer.files))}}>
    {menu.list}
    {!!comments.length && <div className="cchips">{comments.map((c,i) => <span className="cchip" key={i}>
      <button className="go" title={commentWords(c).slice(0,300)} onClick={() => c.path || c.canvas ? openComment(c) : setQuoted(c)}>{!c.path && !c.canvas && <Icon name={c.text ? 'comment' : 'quote'}/>}{c.path ? <code>{commentLine(c)}</code> : <b>{commentLine(c)}</b>}<span>· {(c.text || c.quote).replace(/\s+/g,' ')}</span></button>
      <IconButton name="close" label={say('댓글 빼기')} disabled={busy} onClick={() => draft.change({comments: comments.filter(other => other !== c)})}/></span>)}</div>}
    {!!images.length && <ImageViewer images={images.map(f => ({name: f.name,url: draft.link(f)}))} remove={i => remove(images[i])}/>}
    {!!papers.length && <FileChips files={papers.map(f => ({name: f.name,url: draft.link(f)}))} remove={i => remove(papers[i])}
      unfold={(i,words) => {remove(papers[i]); draft.add(words); back()}}/>}
    <WordBox {...menu.input} value={text} skills={menu.skills} conversation={view?.id} aria-label={say('메시지')} disabled={busy}
      placeholder={touch ? view || cli ? say('메시지 · Task에 전할 말도 여기에') : say('설계, 질문, Task 등록') : hint(sendKey,view,ask?.id === folded ? null : ask)}
      attach={list => void attachments(list)} pasteWords={attachWords} onChange={e => {shown.current = null; menu.input.onChange(e)}}
      onBlur={() => {menu.input.onBlur(); draft.save()}} onKeyDown={type}/>
    <div className="row"><span className="mode-now" aria-live="polite"><Pick label={say('권한 모드')} value={modes[mode]} title={label(say('권한 모드'),'mode')} className="modes" disabled={locked} open={modesOpen} setOpen={setModesOpen}>
      <ChoiceList label={say('권한 모드')} rows={[...modeNames.map(m => ({id: m, name: modes[m], icon: modeIcons[m], on: m === mode, [touch ? 'detail' : 'title']: modeHelp[m],
        run: () => {setModesOpen(false); void changeMode(m); back()}})),
        ...view?.allowed ? [{id: 'allowed', head: <hr/>, name: say('이 대화에서 허용한 것'), side: view.allowed, run: () => {setModesOpen(false); setAllowed(true)}}] : []]}/></Pick></span>
      <ChatModel value={model} models={models?.data?.models || []} conversations={conversations} accounts={accounts} disabled={locked} save={value => void changeModel(value)} back={back}/>
      <input type="file" hidden multiple ref={input}
        onChange={e => {void attachments(Array.from(e.target.files || [])); e.target.value=''}}/>
      <span className="gap"/>
      <IconButton name={wide ? 'min' : 'max'} label={wideLabel} title={label(wideLabel,'wide')} aria-pressed={wide} onClick={() => {setWide(!wide); back()}}/>
      <IconButton name="clip" label={say('파일 붙이기')} title={say('파일 붙이기 · 이미지, PDF, 텍스트')} onClick={() => {if (!busy) input.current?.click()}}/>
      {stoppable && <IconButton name="stop" label={say('응답 멈춤')} title={label(say('응답 멈춤'),'stop')} onClick={stop}/>}
      {working && filled && <IconButton name="later" label={say('끝나면 전달')} title={label(say('끝나면 전달'),'later')} onClick={() => void send(true)}/>}
      {(!working || filled) && <IconButton name="send" className="send" disabled={needsModel} label={sendLabel} title={label(sendLabel,'send')} onClick={() => void send()}/>}
    </div></div></>
  const projectLine = <><button className="ctx" aria-haspopup="dialog" disabled={!!cli} onClick={() => setChoosing(true)}>
    <b>{repo.split(/[\\/]/).pop() || say('플레이그라운드')}</b>{branch?.data?.branch && <><span>·</span><span>⎇ {branch.data.branch}</span></>}
    <span className="p">{repo || say('프로젝트 없이 이 대화만의 빈 폴더에서 시작')}</span></button>
    {choosing && <ProjectChooser repo={repo} projects={projects} select={select} close={() => setChoosing(false)}/>}</>
  return <div className={(view ? 'ccol' : 'empty') + (wide ? ' wide' : '')}><div>{!view && <><h2>{cli ? say('{id}에 대해 물어보세요', {id: cli.id}) : say('무엇을 할까요?')}</h2>
    {cli && <p className="lead">{say('이 Task는 CLI로 등록해서 붙은 대화가 없습니다. 여기서 말하면 이 Task에 붙은 대화가 시작됩니다.')}</p>}</>}
    {box}{!view && projectLine}{models?.error && <div role="alert">{models.error}</div>}{!chosen && defaults?.error && <div role="alert">{defaults.error}</div>}{(error || draftError) && <div role="alert" className="input-error">{error || draftError}</div>}
  </div>{quoted && <TextWindow file={{name: commentLine(quoted), url: 'data:text/plain;charset=utf-8,'+encodeURIComponent(commentWords(quoted))}} close={() => {setQuoted(undefined); back()}}/>}
    {allowed && <Suspense fallback={null}><Allowed conversation={view!.id} close={() => {setAllowed(false); back()}} changed={refresh}/></Suspense>}
    {finding && <Suspense fallback={null}><PastWords conversation={view?.id || ''} repo={view ? view.playground ? '' : view.repo : repo} close={() => setFinding(false)} use={words => {setFinding(false); draft.add(words); back()}}/></Suspense>}</div>
}
