import { useContext, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react'
import { act, keyOf as keyName, useActions } from './actions'
import { conversationEndpoint } from './api'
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
import { say } from './text'
import { toast } from './Toast'
import { useChangeFind } from './useChangeFind'
import { useFileChanges } from './useFileChanges'
import { useHunks } from './useHunks'
import { useKept } from './useKept'
import { useRead } from './useRead'

const none: ChangedFile[] = [], inTwo = 'theora.changes.two', room = 720
/** What stands at the end of the list, folded. */
const asides = [['tests', (n: number) => say('시험 {n}개', {n})], ['made', (n: number) => say('만들어진 파일 {n}개', {n})]] as const

/** What the files of a project changed between two points: the turns of a conversation, or what Git knows. */
export function ConversationChanges({view, conversation, range, file: asked, hit, version, phone, big, choose, openFile, commented, add, mention}: {
  view?: View; conversation: string
  /** See rangeName. */
  range: string
  /** The one to show. */
  file: string; hit?: LineHit; version: string; phone: boolean; big: boolean
  choose: (range: string) => void; openFile: (path: string) => void; commented: Set<string>; add: AddComment; mention: (words: string) => void
}) {
  const address = conversationEndpoint(conversation) + '/diff?' + new URLSearchParams({range})
  const read = useRead<{files: ChangedFile[]; next?: NextCommit}>(address, version), files = read?.data?.files ?? none
  const [folds, setFolds] = useKept<Record<string, boolean>>('changes ' + address, {}), [tree, setTree] = useKept('tree of changes ' + conversation, false)
  const {list, main, aside} = useMemo(() => arrange(files, tree), [files, tree])
  // Whether there are many is settled when they are first seen, so that one more does not fold the rest.
  const first = useRef({address: '', many: false})
  if (files.length && first.current.address !== address) first.current = {address, many: files.length > 10}
  const isOpen = ({path}: ChangedFile) => folds[path] ?? (path === asked || !first.current.many && !aside.made.some(f => f.path === path))
  const isShown = (kind: 'tests' | 'made') => folds['#' + kind] ?? aside[kind].some(f => f.path === asked)
  const open = (path: string) => {
    const kind = asides.map(([kind]) => kind).find(kind => aside[kind].some(f => f.path === path))
    setFolds({...folds, [path]: true, ...kind && {['#' + kind]: true}})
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
  const shown = list.filter(f => { const kind = asideOf(f); return !kind || isShown(kind) })
  const known = useFileChanges(address, wanted ? list.filter(inPatch) : shown, path => !!wanted || isOpen(files.find(f => f.path === path)!))
  const {count, at, hit: found, step} = useChangeFind(box, list, known, wanted, open), looking = !!wanted && list.some(f => inPatch(f) && known[f.path]?.state !== stateOf(f))
  const hunk = useHunks(box, open), look = () => find(words ?? '')
  useActions({findChange: look, nextHunk: () => hunk(1), prevHunk: () => hunk(-1)})
  useAsked(box, address, asked, !hit?.line && !!files.length && shown.every(f => !isOpen(f) || !!known[f.path]))

  const {here} = useContext(Leads).files ?? {}, tool = useRead<{tool: string}>(here && range === 'work' ? conversationEndpoint(conversation) + '/diff-tool' : '', 0)?.data?.tool
  const foldAll = (on: boolean) => setFolds(Object.fromEntries([...list.map(f => f.path), '#tests', '#made'].map(key => [key, on])))
  const row = (file: ChangedFile, flat = false) => <FileRow key={address + file.path} file={file} known={known[file.path]} open={isOpen(file)} flat={flat} hit={file.path === asked ? hit : undefined}
    toggle={() => setFolds({...folds, [file.path]: !isOpen(file)})} conversation={conversation} range={range} address={address} two={two} commented={commented} add={add} mention={mention} here={here} tool={tool} openFile={openFile}
    find={wanted ? {words: wanted, here: found?.path === file.path ? found : undefined} : undefined}/>
  return <div className="changes-view" ref={box}>
    <ChangesHead conversation={conversation} repo={view?.repo ?? ''} turns={view?.turns ?? []} range={range} files={files} choose={choose} two={two} toggleTwo={phone ? undefined : toggleTwo} tree={tree} toggleTree={() => setTree(!tree)} more={[
      [{name: say('찾기'), icon: 'search', side: keyName('findChange'), run: look}],
      [{name: say('모두 펼치기'), icon: 'unfold', run: () => foldAll(true)}, {name: say('모두 접기'), icon: 'fold', run: () => foldAll(false)},
        ...files.some(inPatch) ? [{name: say('패치 복사'), icon: 'copy' as const, run: () => copyPatch(address, files.length)}] : []]]}/>
    {words !== undefined && <FindBar label={say('변경에서 찾기')} words={words} change={find} step={step} close={() => { find(undefined); box.current!.closest<HTMLElement>('.panel-view')!.focus() }}
      status={!!wanted && <>{looking && say('찾는 중') + ' '}{at + 1}/{count}</>}/>}
    <div className="pbody changed">
      {!read && <Loading/>}{read?.error && <div role="alert" className="interp">{read.error}</div>}
      {read?.data && !files.length && <div className="instead"><Icon name="check"/><b>{range === 'work' ? say('커밋 안 한 변경이 없습니다') : range === 'staged' ? say('스테이지에 올린 것이 없습니다') : say('바뀐 파일이 없습니다')}</b></div>}
      {tree ? <Folders files={main} folds={folds} setFolds={setFolds} row={file => row(file, true)}/> : main.map(file => row(file))}
      {asides.map(([kind, name]) => aside[kind].length > 0 && <div key={kind}>
        <button type="button" className="bunch" aria-expanded={isShown(kind)} onClick={() => setFolds({...folds, ['#' + kind]: !isShown(kind)})}><Icon name={isShown(kind) ? 'down' : 'chev'}/>{name(aside[kind].length)}<Counts of={aside[kind]}/></button>
        {isShown(kind) && aside[kind].map(file => row(file))}</div>)}
    </div>
    {view && read?.data?.next && <Commit conversation={conversation} repo={view.repo} next={read.data.next}/>}
  </div>
}

/** Brings the file that was asked for into sight, once: again as long as what is over it is still being read, until the person moves. */
function useAsked(box: RefObject<HTMLElement | null>, address: string, asked: string, read: boolean) {
  const [brought, setBrought] = useKept('brought ' + address, '')
  useLayoutEffect(() => {
    const view = box.current!, done = () => { if (brought !== asked) setBrought(asked) }
    if (brought === asked) return
    const file = asked && [...view.querySelectorAll<HTMLElement>('.df')].find(file => file.dataset.file === asked)
    if (file) view.querySelector('.pbody')!.scrollTop += file.getBoundingClientRect().top - view.querySelector('.pbody')!.getBoundingClientRect().top
    if (read) return done()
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
    if (rest.length) dirs.set(name, [...dirs.get(name) ?? [], file]); else here.push({of: [file]})
  }
  return [...[...dirs].sort(([a], [b]) => a.localeCompare(b)).map(([name, of]) => ({name, of})), ...here]
}

function Folders({files, folds, setFolds, row, depth = 0}: {files: ChangedFile[]; folds: Record<string, boolean>; setFolds: (next: Record<string, boolean>) => void; row: (file: ChangedFile) => ReactNode; depth?: number}) {
  return within(files, depth).map(({name, of}) => {
    if (name === undefined) return <div key={of[0].path} style={{paddingLeft: depth * 14}}>{row(of[0])}</div>
    const path = of[0].path.split('/').slice(0, depth + 1).join('/') + '/', open = folds[path] ?? true
    return <div key={path}><TreeRow depth={depth} shape={open ? 'openf' : 'folder'} name={name} open={open} data-path={path} onClick={() => setFolds({...folds, [path]: !open})}><Counts of={of}/></TreeRow>
      {open && <Folders files={of} folds={folds} setFolds={setFolds} row={row} depth={depth + 1}/>}</div>
  })
}
