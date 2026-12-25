import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { errorText, request, statusOf, type Project } from './api'
import { ago } from './detail'
import { Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { dropSaved, guidePath, readingOf, save, useWritten, write, type Guide, type Guides } from './memory'
import { openUnder, type Line } from './PointMenu'
import { settingRows, type SettingId } from './settingRows'
import { SettingsDialog } from './SettingsControls'
import { say } from './text'
import { toastFailure } from './Toast'
import { useRead } from './useRead'
import './memory.css'

/** Opens a new conversation of a project with words in its box, which the person sends. */
export type Talk = (repo: string, text: string) => void

/** A text in the place of the whole section, with the way back to it. */
export function SettingText({title, note, end, back, children}: {title: ReactNode; note?: ReactNode; end?: ReactNode; back: () => void; children: ReactNode}) {
  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || e.defaultPrevented || e.nativeEvent.isComposing) return
    e.preventDefault(); e.stopPropagation()
    back()
  }
  return <div className="s-text-page" onKeyDown={onKeyDown}><div className="s-head"><IconButton name="back" label={say('뒤로')} onClick={back}/><h2>{title}</h2><small>{note}</small><span className="s-end">{end}</span></div>{children}</div>
}

/** A line that opens a text. */
export function TextRow({of, name, end, bad, open}: {of?: SettingId; name: ReactNode; end?: ReactNode; /** Why conversations do not have it. */ bad?: ReactNode; open: () => void}) {
  return <div className="s-open" data-setting={of}><button type="button" className="s-row" onClick={open}><span>{name}</span><small className="s-end">{end}</small><Icon name="chev"/></button>
    {bad && <small role="alert">{bad}</small>}</div>
}

const barred = (g: Guide) => g.barred && !!g.at && say('권한 규칙이 막아 대화에 들어가지 않습니다')
const characters = (text: string) => say('{n}자', {n: text.length.toLocaleString()})
const nameOf = (g: Guide) => g.name === 'user' ? settingRows.memuser.name : g.name === 'project' ? settingRows.memproj.name : g.name

/** What stands now in only one of the two texts. */
function Differences({mine, theirs, close, take}: {mine: string; theirs: string; close: () => void; take: (text: string) => void}) {
  const own = mine.split('\n'), now = theirs.split('\n'), added = now.filter(line => line && !own.includes(line))
  return <SettingsDialog title={say('그사이 바뀐 곳')} close={close} footer={<><button type="button" className="btn" onClick={close}>{say('닫기')}</button>
    <button type="button" className="btn primary" onClick={() => take([mine.trimEnd(), ...added].filter(Boolean).join('\n') + '\n')}>{say('바뀐 줄을 내 글에 넣기')}</button></>}>
    <p className="dim">{say('+는 지금 파일에만 있는 줄, −는 내 글에만 있는 줄입니다.')}</p>
    <pre className="memory-diff">{[...new Set([...own, ...now])].filter(Boolean).map(line => {
      const [kind, mark] = !own.includes(line) ? ['a','+'] : now.includes(line) ? ['',' '] : ['d','−']
      return <span className={'ln ' + kind} key={line}>{mark} {line}</span>
    })}</pre>
  </SettingsDialog>
}

function MemoryText({guide, repo, note, here, back, saved}: {guide: Guide; repo: string; note: ReactNode; here: boolean; back: () => void; /** What it holds was saved, or could not be. */ saved: () => void}) {
  const mine = useWritten()[repo], text = mine?.text ?? guide.text, clash = !!mine && mine.state !== 'saved' && mine.hash !== guide.hash
  const [comparing, setComparing] = useState(false), box = useRef<HTMLTextAreaElement>(null), name = nameOf(guide), shown = useRef(false)
  const others = useRead<{tool: string; path: string; text: string}[]>(repo ? '' : '/api/memory/external', 0)?.data ?? []
  const keep = useRef((_leaving?: boolean): unknown => undefined)
  keep.current = leaving => mine && mine.state !== 'saved' && void save(repo, leaving).catch(e => {
    if (!shown.current) toastFailure(new Error(name + ' · ' + say('저장하지 않은 글이 있습니다')))
    else if (statusOf(e) !== 409) toastFailure(e)
  }).finally(saved)
  useEffect(() => {
    const leave = () => keep.current(true), e = box.current!
    shown.current = true
    if (!matchMedia('(pointer: coarse)').matches) { e.focus(); e.setSelectionRange(e.value.length, e.value.length) }
    window.addEventListener('pagehide', leave)
    return () => { shown.current = false; window.removeEventListener('pagehide', leave); keep.current() }
  }, [])
  function type(next: string) {
    const hash = mine?.hash ?? guide.hash
    write(repo, next === guide.text && hash === guide.hash ? undefined : {text: next, hash})
  }
  /** Saves it over what the file holds now. */
  function force(text: string) {
    setComparing(false)
    write(repo, {text, hash: guide.hash})
    keep.current()
  }
  /** As typing does, so that the keys take it back. */
  function append(more: string) {
    const e = box.current!
    e.focus(); e.setSelectionRange(e.value.length, e.value.length)
    document.execCommand('insertText', false, (e.value && !e.value.endsWith('\n') ? '\n' : '') + (e.value ? '\n' : '') + more)
    e.scrollTop = e.scrollHeight
  }
  const lines: Line[][] = [others.map(({tool, path, text}) => ({name: say('{tool}의 전역 지침 가져오기', {tool}), icon: 'dl', side: path, run: () => append(text)})),
    here && guide.at ? [{name: say('폴더 열기'), icon: 'folder', run: () => request('/api/memory/reveal', {repo})}] : []]
  return <SettingText title={name} note={note} back={back} end={lines.some(group => group.length) && <IconButton name="more" label={say('더 보기#단추')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, name, lines)}/>}>
    {clash && <div className="memory-clash" role="alert"><span>{say('그사이 바뀌었습니다')}</span><button type="button" className="btn" onClick={() => setComparing(true)}>{say('바뀐 곳 보기')}</button>
      <button type="button" className="btn" onClick={() => force(text)}>{say('내 글로 저장')}</button></div>}
    <textarea ref={box} aria-label={name} spellCheck={false} value={text} onChange={e => type(e.target.value)} onBlur={() => keep.current()}
      placeholder={repo ? say('예: 시험은 npm test로 돌린다. 배포는 사람이 한다.') : say('예: 존댓말로 답한다. 표보다 문장을 좋아한다.')}/>
    {comparing && <Differences mine={text} theirs={guide.text} close={() => setComparing(false)} take={force}/>}
  </SettingText>
}

/** What every new conversation takes in: the memories, which the person changes here too, and the files of instructions of a project. */
export function MemorySettings({version, open, projects, start, go, talk}: {
  version: number; /** The text to show, by its name. */ open: string; projects: Project[]; /** The project of the conversation at hand. */ start: string; go: (address: string) => void; talk: Talk
}) {
  const [chosen, setRepo] = useState(''), [local, setLocal] = useState(0), repo = chosen || (projects.some(p => p.repo === start) ? start : projects[0]?.repo ?? '')
  const read = useRead<Guides>(readingOf(repo), version + local), written = useWritten()
  const {guides, here} = read?.data ?? {guides: [], here: false}, project = projects.find(p => p.repo === repo)?.name ?? ''
  const of = (g: Guide) => g.name === 'user' ? '' : repo, memories = guides.filter(g => ['user','project'].includes(g.name)), files = guides.filter(g => !memories.includes(g))
  useEffect(() => { for (const g of memories) dropSaved(of(g)) }, [read?.data])
  const list = useRef<HTMLElement>(null), left = useRef('')
  // Coming back from a text gives its line the focus.
  useEffect(() => {
    if (!open && left.current) list.current?.querySelector<HTMLElement>('[data-text="' + left.current + '"] button')?.focus()
    left.current = open
  }, [open])
  const back = () => go('/settings/memory')
  if (!read?.data) return read?.error ? <div className="banner err" role="alert">{read.error}</div> : <Loading/>
  const shown = guides.find(g => g.name === open && (memories.includes(g) || g.at))
  if (shown) return memories.includes(shown)
    ? <MemoryText key={of(shown)} guide={shown} repo={of(shown)} here={here} back={back} saved={() => setLocal(n => n + 1)}
        note={shown.name === 'user' ? say('모든 프로젝트의 새 대화에 들어갑니다') : <><span className="priv">{project}</span> · {say('새 대화부터 들어갑니다')}</>}/>
    : <SettingText title={shown.name} note={<span className="priv">{project}</span>} back={back} end={<button type="button" className="s-text" onClick={() => talk(repo, say('{file}를 고쳐 줘. 바꿀 것: ', {file: shown.name}))}><Icon name="comment"/>{say('대화로 고치기')}</button>}>
        <div className="read"><Markdown text={shown.text}/></div></SettingText>
  const memory = (g: Guide, id: SettingId) => {
    const mine = written[of(g)], text = mine?.state === 'saved' ? mine.text : g.text
    return <div data-text={g.name}><TextRow of={id} name={settingRows[id].name} bad={mine?.state === 'failed' ? say('저장하지 않은 글이 있습니다') : barred(g)} open={() => go(guidePath(g.name))}
      end={text.trim() ? characters(text) + (g.at ? ' · ' + ago(g.at) : '') : say('비어 있음')}/></div>
  }
  return <section ref={list}>
    {read.error && <div className="banner err" role="alert">{read.error}</div>}
    <section className="s-group"><div className="s-head"><h2>{say('모든 대화')}</h2><small>{say('말투, 선호처럼 늘 알릴 것. 새 대화부터 들어갑니다')}</small></div>{memory(guides[0], 'memuser')}</section>
    {repo && <section className="s-group"><div className="s-head"><h2>{say('프로젝트#하나')}</h2><span className="s-end"><select className="s-quiet priv" aria-label={say('프로젝트')} value={repo} onChange={e => setRepo(e.target.value)}>
      {projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}</select></span></div>
      {memory(guides[1], 'memproj')}
      {files.map((g, i) => g.at ? <div key={g.name} data-text={g.name}><TextRow of={i ? undefined : 'agents'} name={<code>{g.name}</code>} bad={barred(g)} end={characters(g.text)} open={() => go(guidePath(g.name))}/></div>
        : !i && <div className="s-row" data-setting="agents" key={g.name}><code>{g.name}</code><small>{say('없음')}</small><span className="s-end"><button type="button" className="s-text"
          onClick={() => talk(repo, say('이 저장소를 읽고 AGENTS.md 초안을 써 줘. 빌드와 시험 명령, 폴더 구조, 지킬 규칙만 짧게.'))}><Icon name="comment"/>{say('대화로 만들기')}</button></span></div>)}
    </section>}
  </section>
}
