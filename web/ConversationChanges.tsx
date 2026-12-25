import { useContext, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react'
import { act, keyOf as keyName, useActions } from './actions'
import { conversationEndpoint, type AccountList } from './api'
import { copyPatch, FileRow } from './ChangedFile'
import './changes.css'
import { Counts } from './Changes'
import { Commit } from './Commit'
import { asideOf, inPatch, stateOf, type ChangedFile, type NextCommit } from './comparison'
import { ChangesHead } from './ChangesHead'
import type { AddComment, LineHit } from './Code'
import type { View } from './conversation'
import { TreeRow } from './FileTree'
import { FindBar } from './FindBar'
import { Icon } from './icons'
import { readPreference, savePreference } from './layout'
import { Loading } from './Loading'
import { Leads } from './open'
import { canPull } from './Pull'
import { PullLine } from './PullLine'
import { ReviewHead, reviewOf, ReviewPick } from './Review'
import { say } from './text'
import { toast } from './Toast'
import { useChangeFind } from './useChangeFind'
import { useFileChanges } from './useFileChanges'
import { useHunks } from './useHunks'
import { useKept } from './useKept'
import { useRead } from './useRead'
import { markSeen, useReview } from './useReview'

const none: ChangedFile[] = [], inTwo = 'theora.changes.two', room = 720
/** How many files are drawn before the person asks for more: a folder of packages that Git does not ignore yet has thousands. */
const most = 300
/** What stands at the end of the list, folded. */
const asides = [['tests', (n: number) => say('시험 {n}개', {n})], ['made', (n: number) => say('만들어진 파일 {n}개', {n})]] as const

/** What the files of a project changed between two points: the turns of a conversation, or what Git knows. */
export function ConversationChanges({view, conversation, range, file: asked, hit, version, reviewVersion, accounts, phone, big, choose, openFile, commented, add, mention}: {
  view?: View; conversation: string
  /** See rangeName. */
  range: string
  /** The one to show. */
  file: string; hit?: LineHit; version: string; reviewVersion: number; accounts?: AccountList; phone: boolean; big: boolean
  choose: (range: string) => void; openFile: (path: string) => void; commented: Set<string>; add: AddComment; mention: (words: string) => void
}) {
  const address = conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range})
  const read = useRead<{files: ChangedFile[]; next?: NextCommit}>(address, version), files = read?.data?.files ?? none
  const [folds, setFolds] = useKept<Record<string, boolean>>('changes ' + address, {}), [tree, setTree] = useKept('tree of changes ' + conversation, false)
  const {list, main, aside} = useMemo(() => arrange(files, tree), [files, tree])
  // Whether there are many is settled when they are first seen, so that one more does not fold the rest.
  const first = useRef({address: '', many: false})
  if (files.length && first.current.address !== address) first.current = {address, many: files.length > 10}
  const reviewed = useReview(conversation, reviewVersion), {seen, review, run} = reviewed, isSeen = ({path, sum}: ChangedFile) => seen?.[path] === sum
  const isOpen = (file: ChangedFile) => folds[file.path] ?? (!isSeen(file) && !first.current.many && !aside.made.includes(file))
  const isShown = (kind: 'tests' | 'made') => !!folds['#' + kind]
  const [drawn, draw] = useKept<Record<string, number>>('drawn of changes ' + address, {}), groups = {main, ...aside}
  const cut = (kind: keyof typeof groups) => groups[kind].slice(0, drawn[kind] ?? most)
  const open = (path: string) => {
    const kind = (Object.keys(groups) as (keyof typeof groups)[]).find(kind => groups[kind].some(f => f.path === path)) ?? 'main'
    setFolds({...folds, [path]: true, ...kind !== 'main' && {['#' + kind]: true}})
    const at = groups[kind].findIndex(f => f.path === path)
    if (at >= (drawn[kind] ?? most)) draw({...drawn, [kind]: at + most})
  }

  const box = useRef<HTMLDivElement>(null), [wide, setWide] = useState(false), [asTwo, setTwo] = useState(() => readPreference(inTwo) === '1'), two = asTwo && wide && !phone
  useLayoutEffect(() => {
    const sized = new ResizeObserver(([{contentRect}]) => setWide(contentRect.width >= room))
    sized.observe(box.current!)
    return () => sized.disconnect()
  }, [])
  function toggleTwo() {
    savePreference(inTwo, two ? '' : '1')
    setTwo(!two)
    if (two || wide) return
    if (big) toast(say('두 단으로 보려면 창이 더 넓어야 합니다'))
    else act('bigPanel')
  }

  const [words, find] = useState<string>(), wanted = words?.trim() ?? ''
  const shown = [...cut('main'), ...asides.flatMap(([kind]) => isShown(kind) ? cut(kind) : [])]
  const known = useFileChanges(address, wanted ? list.filter(inPatch) : shown, path => !!wanted || isOpen(files.find(f => f.path === path)!))
  const {count, at, hit: found, step} = useChangeFind(box, list, known, wanted, open), looking = !!wanted && list.some(f => inPatch(f) && known[f.path]?.state !== stateOf(f))
  const hunk = useHunks(box, open), look = () => find(words ?? '')
  useActions({findChange: look, nextHunk: () => hunk(1), prevHunk: () => hunk(-1)})
  const [sent, send] = useState<{path: string; n: number}>()
  const bring = {listed: files.length > 0, read: files.length > 0 && shown.every(f => !isOpen(f) || !!known[f.path]), open: (path: string) => { if (files.some(f => f.path === path)) open(path) }}
  useAsked(box, 'asked ' + address, asked, [asked, hit?.line, hit?.to].join(':'), bring)
  useAsked(box, 'sent ' + address, sent?.path ?? '', String(sent?.n), bring)

  const [picking, setPicking] = useState(false)
  const {here} = useContext(Leads).files ?? {}, tool = useRead<{tool: string}>(here && range === 'work' ? conversationEndpoint(conversation) + '/diff-tool' : '', 0)?.data?.tool
  const foldAll = (on: boolean) => setFolds(Object.fromEntries([...list.map(f => f.path), '#tests', '#made'].map(key => [key, on])))
  function mark(file: ChangedFile) {
    void markSeen(conversation, file.path, isSeen(file) ? '' : file.sum)
    // It folds with the mark, and opens again when that goes: also when the file changes once more.
    setFolds(Object.fromEntries(Object.entries(folds).filter(([path]) => path !== file.path)))
  }
  const row = (file: ChangedFile, flat = false) => <FileRow key={address + file.path} file={file} known={known[file.path]} open={isOpen(file)} flat={flat} hit={file.path === asked ? hit : undefined}
    seen={isSeen(file)} mark={view && (() => mark(file))} review={reviewOf(conversation, review, range, file, view && add)}
    toggle={() => setFolds({...folds, [file.path]: !isOpen(file)})} conversation={conversation} range={range} address={address} two={two} commented={commented} add={add} mention={mention} here={here} tool={tool} openFile={openFile}
    find={wanted ? {words: wanted, here: found?.path === file.path ? found : undefined} : undefined}/>
  const more = (kind: keyof typeof groups) => {
    const left = groups[kind].length - (drawn[kind] ?? most), next = Math.min(left, most)
    return left > 0 && <button type="button" className="bunch" onClick={() => draw({...drawn, [kind]: (drawn[kind] ?? most) + most})}><Icon name="down"/>{say('{n}개 더 보기 · 아래에 파일 {left}개가 더 있습니다', {n: next, left})}</button>
  }
  return <div className="changes-view" ref={box}>
    <ChangesHead conversation={conversation} repo={view?.folder ?? ''} turns={view?.turns ?? []} range={range} files={files} seen={files.filter(isSeen).length} choose={choose} two={two} toggleTwo={phone ? undefined : toggleTwo} tree={tree} toggleTree={() => setTree(!tree)} more={[
      view && files.length ? [{name: say('검토 받기…'), icon: 'eye', off: !!run && !run.failed, run: () => setPicking(true)}] : [],
      [{name: say('찾기'), icon: 'search', side: keyName('findChange'), run: look}],
      [{name: say('모두 펼치기'), icon: 'unfold', run: () => foldAll(true)}, {name: say('모두 접기'), icon: 'fold', run: () => foldAll(false)},
        ...files.some(inPatch) ? [{name: say('패치 복사'), icon: 'copy' as const, run: () => copyPatch(address, files.length)}] : []]]}/>
    {view && <PullLine repo={view.folder}/>}
    <ReviewHead conversation={conversation} reviewed={reviewed} range={range} files={files} choose={choose} open={path => send({path, n: Date.now()})}/>
    {picking && view && <ReviewPick conversation={conversation} range={range} current={view.model} accounts={accounts} close={() => setPicking(false)}/>}
    {words !== undefined && <FindBar label={say('변경에서 찾기')} words={words} change={find} step={step} close={() => { find(undefined); box.current!.closest<HTMLElement>('.panel-view')!.focus() }}
      status={!!wanted && <>{looking && say('찾는 중') + ' '}{at + 1}/{count}</>}/>}
    <div className="pbody changed">
      {!read && <Loading/>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
      {read?.data && !files.length && <div className="instead"><Icon name="check"/><b>{range === 'work' ? say('커밋 안 한 변경이 없습니다') : range === 'staged' ? say('스테이지에 올린 것이 없습니다') : say('바뀐 파일이 없습니다')}</b></div>}
      {tree ? <Folders files={main} most={drawn.main ?? most} folds={folds} setFolds={setFolds} row={file => row(file, true)}/> : cut('main').map(file => row(file))}
      {more('main')}
      {asides.map(([kind, name]) => aside[kind].length > 0 && <div key={kind}>
        <button type="button" className="bunch" aria-expanded={isShown(kind)} onClick={() => setFolds({...folds, ['#' + kind]: !isShown(kind)})}><Icon name={isShown(kind) ? 'down' : 'chev'}/>{name(aside[kind].length)}<Counts of={aside[kind]}/></button>
        {isShown(kind) && <>{cut(kind).map(file => row(file))}{more(kind)}</>}</div>)}
      {read?.data?.next?.apart && <p className="apart dim">{say('다른 Git 저장소라 커밋하지 않는 폴더: {names}', {names: read.data.next.apart.join(', ')})}</p>}
    </div>
    {view && read?.data?.next && <Commit conversation={conversation} repo={view.folder} next={read.data.next} pull={view.worktree && canPull(view)}/>}
  </div>
}

/** Opens the file that was asked for and brings it into sight, or its line, once for each time it was: again as long as what is
 * over it is still being read, until the person moves. */
function useAsked(box: RefObject<HTMLElement | null>, key: string, path: string, time: string, {listed, read, open}: {listed: boolean; read: boolean; open: (path: string) => void}) {
  const [opened, setOpened] = useKept('opened ' + key, ''), [brought, setBrought] = useKept(key, '')
  useLayoutEffect(() => {
    if (!path || opened === time || !listed) return
    setOpened(time)
    open(path)
  })
  useLayoutEffect(() => {
    if (!path || brought === time) return
    const view = box.current!, body = view.querySelector('.pbody')!, done = () => setBrought(time)
    const file = [...view.querySelectorAll<HTMLElement>('.df')].find(file => file.dataset.file === path), line = file?.querySelector('.l.hit')
    if (file) body.scrollTop += (line ?? file).getBoundingClientRect().top - body.getBoundingClientRect().top - (line ? body.clientHeight / 2 : 0)
    if (read && opened === time) return done()
    for (const event of ['wheel', 'pointerdown', 'keydown']) view.addEventListener(event, done, {passive: true})
    return () => { for (const event of ['wheel', 'pointerdown', 'keydown']) view.removeEventListener(event, done) }
  })
}

/** The files in the order they stand in, and the ones at the end apart. */
function arrange(files: ChangedFile[], tree: boolean) {
  const aside = {tests: files.filter(f => asideOf(f) === 'tests'), made: files.filter(f => asideOf(f) === 'made')}
  const flat = (dir: ChangedFile[], depth = 0): ChangedFile[] => within(dir, depth).flatMap(({of, name}) => name === undefined ? of : flat(of, depth + 1))
  const rest = files.filter(f => !asideOf(f)), main = tree ? flat(rest) : rest
  return {main, aside, list: [...main, ...aside.tests, ...aside.made]}
}
/** What is in a folder that deep: the folders in it by their names, and then its files. */
function within(files: ChangedFile[], depth: number) {
  const dirs = new Map<string, ChangedFile[]>(), here: {name?: string; of: ChangedFile[]}[] = []
  for (const file of files) {
    const [name, ...rest] = file.path.split('/').slice(depth)
    if (!rest.length) here.push({of: [file]})
    else if (dirs.has(name)) dirs.get(name)!.push(file)
    else dirs.set(name, [file])
  }
  return [...[...dirs].sort(([a], [b]) => a.localeCompare(b)).map(([name, of]) => ({name, of})), ...here]
}

/** The first ones, as many as are wanted, in their folders. */
function Folders({files, most, folds, setFolds, row, depth = 0}: {files: ChangedFile[]; most: number; folds: Record<string, boolean>; setFolds: (next: Record<string, boolean>) => void; row: (file: ChangedFile) => ReactNode; depth?: number}) {
  let left = most
  return within(files, depth).map(({name, of}) => {
    const most = left
    left -= of.length
    if (most <= 0) return null
    if (name === undefined) return <div key={of[0].path} style={{paddingLeft: depth * 14}}>{row(of[0])}</div>
    const path = of[0].path.split('/').slice(0, depth + 1).join('/') + '/', open = folds[path] ?? true
    return <div key={path}><TreeRow depth={depth} shape={open ? 'openf' : 'folder'} name={name} open={open} data-path={path} onClick={() => setFolds({...folds, [path]: !open})}><Counts of={of}/></TreeRow>
      {open && <Folders files={of} most={most} folds={folds} setFolds={setFolds} row={row} depth={depth + 1}/>}</div>
  })
}
