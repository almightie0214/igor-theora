import { lazy, Suspense, useContext, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { act, keyFor, keyName, tip, Under, useActions, useOffers, type ActionId } from './actions'
import { conversationEndpoint, conversationPath, errorText, request, startPath, taskPath, type AccountList, type Project, type Task } from './api'
import { leaveHelp, leaveIcons, leaveOf, leaves, type Conversation, type Leave, type Mode, type Pending, type View, isWorking, living } from './conversation'
import { availableModel, ChatModel, freeAgain, looseModel, offered, type ChatModels, type Target } from './ChatModel'
import { Dot, states, type Attention, type Attentions } from './attention'
import { Icon, IconButton } from './icons'
import { useComposerMenu } from './ComposerMenu'
import { Attachments, takesFiles } from './Attachments'
import { hidden } from './look'
import { TextWindow } from './FileChips'
import { LeaveOut } from './LeaveOut'
import type { SkillList } from './SkillSettings'
import { oneLine, firstWords } from './Secret'
import { useRead } from './useRead'
import type { CardPanelProps } from './Chat'
import type { PanelComment } from './Code'
import { commentIcon, commentLine, commentWords, ranComment } from './comments'
import { ContextRing } from './ContextRing'
import { Jobs } from './Jobs'
import { lookedAt, useLookedAt } from './looking'
import { Permission } from './Permission'
import { QuestionCard } from './Question'
import { hasWords, useDraft, type Draft, type DraftFile } from './draft'
import { Pick } from './Pick'
import { PlanCard } from './Plan'
import { BranchPick } from './BranchPick'
import { Comparing, CompareModels } from './CompareModels'
import { useLongPress } from './menu'
import { openUnder } from './PointMenu'
import { PickTime, sendTimes } from './When'
import { comparedWith, comparePath } from './compared'
import { Where, WorksHere } from './Where'
import { WorktreeButton } from './Worktree'
import { usePreferences, type Preferences } from './preferences'
import { useFilesChanged } from './projectEvents'
import { ChoiceList } from './SearchList'
import { putLines, selectedWords } from './selection'
import { Start } from './Start'
import { renamed } from './page'
import { shortOf } from './pages'
import { say } from './text'
import type { Run } from './typing'
import { PullRow, PullWindow, canPull } from './Pull'
import { WaitingWords } from './WaitingWords'
import { WordBox } from './WordBox'
import { toast, toastFailure } from './Toast'
import { Dictation } from './Dictation'

const PastWords = lazy(() => import('./PastWords'))
const Allowed = lazy(() => import('./Allowed'))
const Projects = lazy(() => import('./Projects'))

/** What the empty box says: what can be done now, or one more thing to know after every word sent. */
function hint(send: Preferences['send'], view?: View, ask?: Pending | null) {
  const key = (id: ActionId) => keyName(keyFor(id, send)!)
  if (ask) return ask.kind === 'plan' ? say('Enter 승인 · 고칠 것이 있으면 여기에') : ask.kind === 'permission' ? say('숫자로 고르기 · Enter 보내기 · Esc 거부 이유 적기')
    : ask.questions!.length > 1 ? say('숫자로 고르기 · Enter 다음 · Tab 다음 질문') : ask.questions![0].options.length ? say('숫자로 고르기 · Enter 보내기')
    : say('여기에 써도 답이 됩니다 · {key} 보내기', {key: key('send')})
  if (view && isWorking(view)) return say('{now} 바로 전달 · {later} 끝나면 전달 · Esc 멈춤', {now: key('send'), later: key('later')})
  const tips = [
    say('메시지 · Task에 전할 말도 여기에'),
    say('@로 파일을, /로 스킬과 동작을 부릅니다'),
    say('↑ 지난 말 · {key} 지난 말 찾기', {key: key('past')}),
    say('{key}으로 권한 모드를 바꿉니다', {key: key('mode')}),
    say('대화의 글을 긁으면 인용하거나 댓글을 달 수 있습니다'),
    say('{key}로 쓰던 글을 치워 두고 다른 말을 먼저 할 수 있습니다', {key: key('aside')}),
    say('!로 시작하면 터미널에서 명령을 실행합니다'),
    say('{key} 하던 일은 두고 따로 묻기', {key: key('question')}),
    say('{key} 보낸 말로 되감기', {key: key('rewind')}),
    say('{key} 단축키 모두 보기', {key: key('keys')}),
  ]
  return view ? tips[(view.words?.length || 0) % tips.length] : say('설계, 질문, Task 등록')
}
/** What the person looks at in the panel, which goes with the words as one line unless they turn it off. */
function Looking({conversation}: {conversation: string}) {
  const {looking, save} = usePreferences(), name = useLookedAt(conversation)
  return name && <div className={'looking'+(looking ? '' : ' off')}>
    <IconButton name={looking ? 'eye' : 'eyeOff'} label={say('보고 있는 것 붙이기')} aria-pressed={looking} onClick={() => void save({looking: !looking})}
      title={looking ? say('보내면 이 한 줄이 말에 붙습니다. 누르면 끕니다') : say('보고 있는 것을 말에 붙이지 않습니다. 누르면 켭니다')}/>
    {looking && <code className="priv" title={hidden(name)}>{/^https?:/.test(name) ? shortOf(name) : name.split(/[\\/]/).pop()}</code>}</div>
}
// A paste over either goes beside the words as a file: it would bury what the person says about it.
const longLines = 20, longLetters = 2000

export function Composer({view,runInShell,cli,project,projects,conversations,live,listed,accounts,models,selectRepo,navigate,refresh,version,listVersion,draft,openComment,setCard,openCard,answered,standing,unfold}: CardPanelProps & {
  conversations: Conversation[]; /** What each of them shows now. */ live: Attentions; accounts?: AccountList; models: ChatModels
  /** The conversations and projects have been read. */
  listed: boolean
  view?: View; /** Runs a command in a shell of this conversation. */ runInShell: (command: string, from: Run) => void; cli?: Task; draft: Draft; openComment: (c: PanelComment) => void; version:number; listVersion:number; project: string; selectRepo: (repo:string) => void; projects: Project[]; navigate: (path: string) => void; refresh: () => void
  /** The card over the message box has been answered. */
  answered: () => void
  /** What goes on in the conversation while the panel lies over it, and the way back to it. */
  standing?: Attention; unfold: () => void
}) {
  const {words, stash, arriving, error: draftError, sending: busy, start} = useDraft(draft, view?.rewind)
  const {text,files,comments} = words
  const filled = hasWords(words)
  const {send: sendKey, looking} = usePreferences()
  const [error,setError] = useState('')
  const [dictated,setDictated] = useState('')
  const [choosing,setChoosing] = useState(false)
  const [wide,setWide] = useState(false)
  const [modesOpen,setModesOpen] = useState(false)
  const [finding,setFinding] = useState(false)
  const [allowed,setAllowed] = useState(false)
  const [pulling,setPulling] = useState(false)
  const [picking,setPicking] = useState(false)
  const [quoted,setQuoted] = useState<PanelComment>()
  const [timing,setTiming] = useState(false)
  // The card folded to one line. The next one comes open.
  const [folded,setFolded] = useState('')
  const repo = cli?.repo || project, left = start.left_out ?? [], apart = repo ? start.apart ?? null : null
  // A shell belongs to a conversation, so before the first word it is one like any other.
  const command = !!view && text.startsWith('!') && !comments.some(c => c.sent)
  const menu = useComposerMenu({text, setText: draft.type, repo: view?.folder ?? repo, conversations, view, command})
  // Every reading is a git call: when the page opens, and after a turn or what a person did here, which may have switched it.
  const on = view ? !view.playground && (!view.worktree || view.worktree.state === 'made') && view.folder : repo
  const changed = useFilesChanged(on || '')
  const branch = useRead<{branch:string}>(on ? '/api/projects/branch?repo='+encodeURIComponent(on) : '',(view?.items.findLast(it => it.kind === 'done')?.id || 0) + '/' + changed)?.data?.branch
  const [modeBusy,setModeBusy] = useState(false)
  const defaults = useRead<{model:Target|null}>(view ? '' : '/api/conversations/defaults',version+listVersion)
  // The mode of the project may take a git call to read, so it is read again only once a conversation came, went or changed its
  // own, or, when it could not be read, with the list.
  const [missed,setMissed] = useState(0)
  const last = useRead<{mode:Mode}>(view ? '' : '/api/conversations/defaults?project='+encodeURIComponent(repo),view ? '' : conversations.map(c => c.id+living(c)?.mode).sort().join()+missed)
  useEffect(() => { if (last?.error) setMissed(n => n+1) },[version+listVersion])
  const newMode = start.mode || last?.data?.mode || ''
  const leave = leaveOf(view ?? {mode: newMode || 'default', planning: start.planning})
  const model = view ? view.model : availableModel(models?.data?.models,start.model ?? defaults?.data?.model)
  useEffect(() => { if (!view) draft.begins = {project: repo, task: cli?.id || '', mode: start.mode || '', planning: !!start.planning, model: model ?? null, left_out: left, apart} })
  // The same words can go to several models, each in a conversation of its own.
  const several = apart?.models, comparable = !view && !cli && !!branch
  const loose = (several ?? [model]).map(m => looseModel(models?.data?.models ?? [], m)).find(Boolean) ?? ''
  const unready = !view && (!newMode || !model && !several)
  // Words sent now would leave without a file that is still on its way.
  const held = unready || arriving.length > 0
  const input = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => {alive.current = false} },[])
  function select(value: string) {
    if (value !== repo) draft.choose({apart: null})
    selectRepo(value); setChoosing(false); setError('')
  }
  const attachments = (list: File[]) => draft.attach(list, why => {
    if (alive.current) setError(why)
    else if (why) toastFailure(why)
  })
  function attachWords(pasted: string) {
    const n = pasted.trimEnd().split(/\r\n?|\n/).length
    if (n <= longLines && pasted.length <= longLetters) return false
    attachments([new File([pasted], say('붙여 넣은 글 {n}줄', {n}))])
    return true
  }
  const remove = (file: DraftFile) => {if (!busy) draft.change({files: files.filter(f => f !== file)})}
  async function send(how: '' | 'later' | 'stay' = '', at?: string) {
    if (command && text.slice(1).trim()) return runCommand()
    if (held || busy || modeBusy || !filled) return
    setError('')
    try {
      const seen = view && lookedAt(view.id)
      await draft.send(async ({text,files,comments}) => {
        if (view) return request(conversationEndpoint(view.id)+'/messages',{text,files,...comments.length ? {comments} : {},...looking && seen ? {looking: seen} : {},later: how === 'later', at})
        const c = await request<Conversation>('/api/conversations',{project:repo,task:cli?.id || '',mode:newMode,planning:start.planning,model:several?.[0] ?? model,left_out:left,apart,text,files,...comments.length ? {comments} : {},box:draft.number,at})
        if (how === 'stay') toast(say('시작했습니다'))
        else renamed(cli ? taskPath(cli.id) : startPath(draft.number), several ? comparePath(c.id) : conversationPath(c.id))
      }, how === 'stay')
      setWide(false)
      refresh()
    } catch (err) {
      if (alive.current) setError(errorText(err))
      else toast(errorText(err))
    }
  }
  /** What the person has the shell do they did themselves. The assistant hears of it with the next words, from what it printed. */
  function runCommand() {
    draft.change({text: ''})
    runInShell(text.slice(1), {back: () => draft.change({text: [text, draft.read().words.text].filter(Boolean).join('\n')}), ended: ran => {
      draft.change({comments: [...draft.comments(), ranComment(ran)]})
      if (!field.current?.isConnected || matchMedia('(max-width: 759.98px)').matches) toast(say('입력창에 붙였습니다'))
    }})
  }
  async function changeMode(value: Leave) {
    if (value === 'plan' && loose) return toast(loose)
    const chosen = value === 'plan' ? {planning: true} : {mode: value, planning: false}
    if (!view) return draft.choose({project: repo, ...chosen})
    setModeBusy(true); setError('')
    try {await request(conversationEndpoint(view.id)+'/mode',chosen,undefined,'PUT'); refresh()}
    catch (err) {setError(errorText(err))}
    finally {setModeBusy(false)}
  }
  async function changeModel(value: Target) {
    if (!view) return draft.choose({model: value})
    setModeBusy(true); setError('')
    try {await request(conversationEndpoint(view.id)+'/model',value,undefined,'PUT'); refresh()}
    catch (err) {setError(errorText(err))}
    finally {setModeBusy(false)}
  }
  const working = isWorking(view)
  const stoppable = working || view?.status === 'preparing'
  async function stop() {
    // The words come back into the box when nothing has come of them. What was just typed goes aside then.
    void draft.settle()
    try {
      const {returned} = await request<{returned: boolean}>(conversationEndpoint(view!.id)+'/interrupt',{})
      if (returned && !matchMedia('(pointer: coarse)').matches) back()
      refresh()
    } catch (err) {setError(errorText(err))}
  }
  const field = menu.input.ref
  // What was over the page goes first, and gives the focus back to where it came from. A person who went to the other
  // side meanwhile keeps the focus there.
  const back = () => requestAnimationFrame(() => {if (!field.current?.closest('.panes > :not(.on)')) field.current?.focus()})
  // What the arrows show of the words sent here; anything typed ends it.
  const shown = useRef<number>(null)
  function recall(step: -1 | 1) {
    if (shown.current === null && (text || step > 0) || !view) return false
    const sent = [...view.items,...view.sent].flatMap(it => it.kind === 'human' && it.text ? [it.text] : [])
    const at = Math.max(0,(shown.current ?? sent.length) + step)
    if (!sent.length) return false
    shown.current = at < sent.length ? at : null
    draft.change({text: sent[at] ?? ''})
    return true
  }
  const locked = modeBusy || busy
  // The model in use may not be one that can be held to reading.
  const names = Object.keys(leaves) as Leave[], open = names.filter(name => name !== 'plan' || !loose)
  useActions({
    box: () => field.current?.focus(), stop: stoppable && stop, wide: () => {setWide(!wide); back()},
    quote: !!view && !busy && (() => {
      const quote = selectedWords()
      if (!quote) return putLines()
      draft.change({comments: [...draft.comments(),{path:'',line:0,range:'',quote,text:''}]})
      getSelection()?.removeAllRanges()
      back()
    }),
    pull: canPull(view) && (() => setPulling(true)), past: () => setFinding(true), aside: filled && !busy && draft.putAside,
    mode: !locked && (() => void changeMode(open[(open.indexOf(leave) + 1) % open.length])),
    learn: !!view && !busy && (() => {draft.add(say('이번 대화에서 앞으로도 지킬 것을 골라 줘. 먼저 보여 주고, 내가 좋다고 하면 기억 파일에 써 줘.')); back()}),
    skill: !!view && !busy && (() => {
      request<SkillList>('/api/skills').then(({dir}) => draft.add(say('이 대화에서 한 일을 스킬로 만들어 줘. `{dir}`에 영문 이름으로 폴더를 만들고, 그 안 `SKILL.md`의 앞머리에 name과 description을 넣고, 다시 할 때 따라 할 순서를 적어 줘.', {dir}))).catch(e => setError(errorText(e)))
      back()
    }),
    plan: !locked && leave !== 'plan' && (() => {void changeMode('plan'); back()}),
  })
  useOffers(() => locked ? [] : open.map(m => ({id: 'mode:' + m, icon: leaveIcons[m], name: say('권한 모드: {name}', {name: leaves[m]}), run: () => void changeMode(m)})))
  // A touch keyboard's Enter is a line break; the buttons send.
  const touch = matchMedia('(pointer: coarse)').matches, under = useContext(Under)
  // Opening a conversation leaves the person ready to type. A touch keyboard would cover what they came to read.
  useEffect(() => {
    const at = document.activeElement
    if (!touch && !under && (!at || at === document.body || at.closest('.side'))) field.current?.focus({preventScroll: true})
  },[touch,field])
  function type(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || menu.handleKey(e)) return
    const ctrl = e.ctrlKey || e.metaKey
    if (e.key === 'Escape' && wide) {e.preventDefault(); setWide(false)}
    else if (e.key === 'Enter' && !touch) {
      const goes = sendKey === 'enter' ? !e.shiftKey && (ctrl ? 'later' : 'now') : ctrl && (e.shiftKey ? 'later' : 'now')
      if (goes) {e.preventDefault(); void send(goes === 'now' ? '' : staying ? 'stay' : working ? 'later' : '')}
    } else if ((e.key === 'ArrowUp' || e.key === 'ArrowDown') && !e.altKey && !ctrl && !e.shiftKey && recall(e.key === 'ArrowUp' ? -1 : 1)) e.preventDefault()
  }
  const label = (name: string, id: ActionId) => touch ? undefined : tip(name,id,keyFor(id,sendKey))
  // Only on the screen of a new conversation can the next one be written right away.
  const staying = !view && !cli
  const sendLabel = command ? say('터미널에서 실행') : working ? say('바로 전달') : say('보내기')
  const wideLabel = wide ? say('입력창 되돌리기') : say('입력창 넓히기')
  const timed = filled && !command && !unready
  const sendLater = (pressed: Element) => timed && !held && openUnder(pressed,say('나중에 보내기'),sendTimes({later: working ? () => send('later') : undefined, free: several ? undefined : freeAgain(model,accounts), send: at => send('',at), pick: () => setTiming(true)}))
  const hold = useLongPress<HTMLButtonElement>(sendLater)
  const widen = () => {setWide(!wide); back()}, attach = () => {if (!busy) input.current?.click()}
  // Where the box is narrow this holds what has no room beside the model and the buttons that send.
  const more = (pressed: Element) => openUnder(pressed,say('더 보기'),[[{name: say('파일 붙이기'), icon: 'clip', run: attach},
    {name: say('받아쓰기'), icon: 'mic', off: locked, run: () => act('dictate')}, {name: wideLabel, icon: wide ? 'min' : 'max', run: widen}]])
  const ask = view?.pending
  const card = view && ask && {p: ask, conversation: view.id, refresh: () => {refresh(); answered()}, setCard, openCard, back: () => {if (!touch) back()},
    folded: ask.id === folded, fold: () => {setFolded(ask.id === folded ? '' : ask.id); if (!touch) back()}}
  const box = <>{standing && !card && standing.state !== 'seen' && <button type="button" className="standline" title={say('누르면 패널이 줄고 대화가 보입니다')} onClick={() => {unfold(); back()}}>
      <Dot at={standing}/><b>{standing.kind === 'error' ? say('오류') : standing.kind === 'answer' && standing.state === 'wait' ? say('답이 왔습니다') : states[standing.state]}</b><span>{oneLine(standing.line ?? '')}</span></button>}
    {card && (ask.kind === 'question' ? <QuestionCard key={ask.id} {...card}/> : ask.kind === 'plan' ? <PlanCard key={ask.id} {...card} view={view} navigate={navigate}/> : <Permission key={ask.id} {...card} view={view}/>)}
    {view && <Jobs view={view} navigate={navigate}/>}
    {stash.map(aside => <div className="stashrow" key={aside.id}>
      <button type="button" className="go" title={[say('누르면 입력창으로 돌아옵니다'),firstWords(aside.text)].filter(Boolean).join('\n')} disabled={busy} onClick={() => {draft.takeBack(aside); back()}}>
        <Icon name={aside.erased ? 'undo' : 'stash'}/><b>{aside.erased ? say('지운 글') : say('치워 둔 글')}</b>
        <span>{oneLine(aside.text) || say('붙인 것 {n}개', {n: aside.files.length + aside.comments.length})}</span></button>
      <IconButton name="trash" label={say('지우기')} disabled={busy} onClick={() => draft.drop(aside)}/></div>)}
    {view && <PullRow view={view}/>}
    {!!view?.waiting.length && <WaitingWords view={view} refresh={refresh} fail={setError} keep={draft.add}/>}
    <div className={'cbox' + (command ? ' command' : '')} {...takesFiles(list => {if (!busy) attachments(list)})}>
    {menu.list}
    {view && <Looking conversation={view.id}/>}
    {!!comments.length && <div className="cchips" data-words={comments.some(c => ask?.kind !== 'plan' || !c.plan || c.sent) || undefined}>{comments.map((c,i) => <span className="cchip" key={i}>
      <button className="go" title={firstWords(commentLine(c)+'\n\n'+commentWords(c))} onClick={() => !c.sent && (c.path || c.canvas || c.plan) ? openComment(c) : setQuoted(c)}>{!c.path && !c.canvas && <Icon name={commentIcon(c)}/>}{c.path ? <code>{commentLine(c)}</code> : <b>{commentLine(c)}</b>}{!!(c.text || c.quote || c.page) && <span>· {oneLine(c.text || c.quote || c.page!.code)}</span>}</button>
      <IconButton name="close" label={say('댓글 빼기')} disabled={busy} onClick={() => draft.change({comments: comments.filter(other => other !== c)})}/></span>)}</div>}
    <Attachments files={files} arriving={arriving} link={draft.link} remove={remove} unfold={(file,words) => {remove(file); draft.add(words); back()}}/>
    {command && <Icon name="term"/>}<WordBox {...menu.input} value={text} command={command} skills={menu.skills} conversation={view?.id} aria-label={say('메시지')} readOnly={busy}
      placeholder={(touch || under) && ask?.kind === 'plan' ? say('고칠 것이 있으면 여기에') : touch || under ? view || cli ? say('메시지 · Task에 전할 말도 여기에') : say('설계, 질문, Task 등록') : hint(sendKey,view,ask?.id === folded ? null : ask)}
      attach={attachments} pasteWords={attachWords} onChange={e => {shown.current = null; menu.input.onChange(e)}}
      onBlur={() => {menu.input.onBlur(); draft.save()}} onKeyDown={type}/>
    {dictated && <output className="dictated" aria-label={say('받아쓰기')} ref={el => {if (el) el.scrollTop = el.scrollHeight}}><Icon name="mic"/>{dictated}</output>}
    <div className={'row' + (filled ? ' filled' : '') + (filled && stoppable ? ' crowded' : '')}><IconButton name="plus" className="more-ways" label={say('더 보기')} aria-haspopup="menu" onClick={e => more(e.currentTarget)}/>
      <span className="mode-now" aria-live="polite"><Pick label={say('권한 모드')} value={leaves[leave]} icon={leaveIcons[leave]} title={label(say('권한 모드'),'mode')} className="modes" disabled={locked} open={modesOpen} setOpen={setModesOpen}>
      <ChoiceList label={say('권한 모드')} rows={[...names.map(m => ({id: m, name: leaves[m], icon: leaveIcons[m], on: m === leave, ...m === 'plan' && loose ? {off: loose, detail: loose, tall: true} : {[touch ? 'detail' : 'title']: leaveHelp[m]},
        run: () => {setModesOpen(false); void changeMode(m); back()}})),
        ...view?.allowed ? [{id: 'allowed', head: <hr/>, name: say('이 대화에서 허용한 것'), side: view.allowed, run: () => {setModesOpen(false); setAllowed(true)}}] : []]}/></Pick></span>
      {several ? <Comparing models={several} open={() => setPicking(true)} disabled={locked}/>
        : <ChatModel value={model} models={models?.data?.models || []} conversations={conversations} accounts={accounts} disabled={locked} reads={leave === 'plan'} workModel={models?.data?.implementer} compare={comparable ? () => setPicking(true) : undefined} save={value => void changeModel(value)} back={back}/>}
      <input type="file" hidden multiple ref={input}
        onChange={e => {attachments(Array.from(e.target.files || [])); e.target.value=''}}/>
      <span className="gap"/>
      {view && (view.worktree ? <WorktreeButton view={view} branch={branch || view.worktree.branch}/> : branch && <BranchPick repo={view.folder} branch={branch} className="branch-now"/>)}
      {view && <ContextRing view={view}/>}
      <IconButton name={wide ? 'min' : 'max'} className="widen" label={wideLabel} title={label(wideLabel,'wide')} aria-pressed={wide} onClick={widen}/>
      <IconButton name="clip" className="attach" label={say('파일 붙이기')} title={say('파일 붙이기 · 이미지, PDF, 텍스트')} onClick={attach}/>
      <Dictation disabled={locked} preview={setDictated} insert={words => { const before = draft.read().words.text; draft.type(before + (before && !/\s$/.test(before) ? ' ' : '') + words); back() }}/>
      {stoppable && <IconButton name="stop" label={say('응답 멈춤')} title={label(say('응답 멈춤'),'stop')} onClick={stop}/>}
      {working && filled && !command && <IconButton name="later" label={say('끝나면 전달')} title={label(say('끝나면 전달'),'later')} disabled={held} onClick={() => void send('later')}/>}
      {staying && filled && <IconButton name="keep" label={say('보내고 여기 남기')} title={label(say('보내고 여기 남기'),'stay')} disabled={held} onClick={() => void send('stay')}/>}
      {timed && <IconButton name="down" className="send-when" label={say('나중에 보내기')} aria-haspopup="menu" disabled={held} onClick={e => sendLater(e.currentTarget)}/>}
      {(!working || filled) && <IconButton name="send" className="send" disabled={held && !command} label={sendLabel} title={label(sendLabel,'send')} onContextMenu={hold.contextMenu} onPointerDown={hold.start} onPointerMove={hold.move} onPointerUp={hold.cancel} onPointerCancel={hold.cancel}
        onClick={() => {if (hold.suppressClick.current) hold.suppressClick.current = false; else void send()}}/>}
    </div></div></>
  const projectLine = <><div className={repo ? 'ctx-lines two' : 'ctx-lines'}><button className="ctx" aria-haspopup="dialog" disabled={!!cli} onClick={() => setChoosing(true)}>
    <b className={repo && 'priv'}>{repo.split(/[\\/]/).pop() || say('플레이그라운드')}</b>
    <span className={repo ? 'p priv' : 'p'}>{repo || say('프로젝트 없이 이 대화만의 빈 폴더에서 시작')}</span></button>{repo && <Where repo={repo} branch={branch} apart={apart} set={apart => draft.choose({apart})} version={changed} back={back}/>}
    <LeaveOut repo={repo} left={left} set={left_out => draft.choose({left_out})}/></div>
    {repo && branch && !apart && <WorksHere conversations={conversations} live={live} repo={repo} set={() => {draft.choose({apart: {branch: '', changes: false}}); back()}}/>}
    {choosing && <Suspense fallback={null}><Projects projects={projects} chosen={repo} none={{name: say('플레이그라운드'), detail: say('프로젝트 없이 이 대화만의 빈 폴더에서 시작'), icon: 'cube'}}
      pick={value => {select(value); back()}} close={() => {setChoosing(false); back()}}/></Suspense>}</>
  return <div className={(view ? 'ccol' : 'empty') + (wide ? ' wide' : '')}><div>{!view && <><h2>{cli ? say('{id}에 대해 물어보세요', {id: cli.id}) : say('무엇을 할까요?')}</h2>
    {cli && <p className="lead">{say('이 Task는 CLI로 등록해서 붙은 대화가 없습니다. 여기서 말하면 이 Task에 붙은 대화가 시작됩니다.')}</p>}</>}
    {box}{!view && projectLine}
    {!view && !cli && listed && accounts && models?.data && <Start accounts={accounts} models={models.data.models.some(offered)} problem={Object.values(models.data.problems)[0]} repo={repo} projects={projects} conversations={conversations}
      words={text} suggest={words => {draft.change({text: words}); back()}} selectRepo={value => {select(value); back()}} navigate={navigate}/>}
    {models?.error && <div role="alert">{models.error}</div>}{!start.mode && (last?.error || defaults?.error) && <div role="alert">{last?.error || defaults?.error}</div>}{(error || draftError) && <div role="alert" className="input-error">{error || draftError}</div>}
  </div>{quoted && <TextWindow file={{name: commentLine(quoted), url: 'data:text/plain;charset=utf-8,'+encodeURIComponent(commentWords(quoted))}} close={() => {setQuoted(undefined); back()}}/>}
    {picking && <CompareModels models={models?.data?.models ?? []} accounts={accounts} conversations={conversations} value={model} chosen={several} reads={leave === 'plan'} close={() => {setPicking(false); if (!touch) back()}}
      set={models => draft.choose({apart: models && {branch: '', changes: false, ...apart, models}})}/>}
    {timing && <PickTime title={say('나중에 보내기')} pick={at => void send('',at)} close={() => {setTiming(false); if (!touch) back()}}/>}
    {pulling && view && <PullWindow of={view} others={comparedWith(conversations, view)} navigate={navigate} close={() => {setPulling(false); if (!touch) back()}}/>}
    {allowed && <Suspense fallback={null}><Allowed conversation={view!.id} close={() => {setAllowed(false); back()}} changed={refresh}/></Suspense>}
    {finding && <Suspense fallback={null}><PastWords conversation={view?.id || ''} repo={view ? view.playground ? '' : view.project : repo} close={() => setFinding(false)} use={words => {setFinding(false); draft.add(words); back()}}/></Suspense>}</div>
}
