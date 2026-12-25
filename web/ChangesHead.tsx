import { conversationEndpoint, request } from './api'
import { rangeName, type ChangedFile, type ProjectGit } from './comparison'
import { Counts, totals } from './Changes'
import type { TurnStart } from './conversation'
import { timeOf } from './detail'
import { bringBack, undoName, type Undo } from './discard'
import { IconButton } from './icons'
import { openMenu, openUnder, type Line } from './PointMenu'
import { say } from './text'
import { toastFailure } from './Toast'

/** What is compared, how much of it changed, and how it is shown. */
export function ChangesHead({conversation, repo, turns, range, files, seen, choose, two, toggleTwo, tree, toggleTree, more}: {
  conversation: string; repo: string; turns: TurnStart[]; range: string; files?: ChangedFile[]; /** How many of them the person has seen. */ seen: number; choose: (range: string) => void
  two: boolean; /** Not where two columns have no room. */ toggleTwo?: () => void; tree: boolean; toggleTree: () => void; more: Line[][]
}) {
  const row = (to: string, side?: string, name = rangeName(to)): Line => ({name, side, chosen: to === range, run: () => choose(to)})
  async function ranges(pressed: Element) {
    // Commits and branches come and go without a word to the screen, so they are read each time.
    const [git, undone] = await Promise.all([
      repo ? request<ProjectGit>('/api/projects/git?' + new URLSearchParams({repo})).catch(toastFailure) : undefined,
      request<{undos: (Undo & {at: string})[]}>(conversationEndpoint(conversation) + '/undo').catch(toastFailure)])
    const {base = '', branch = '', commits = []} = git ?? {}, others = [...git?.branches ?? [], ...git?.remotes ?? []].filter(name => name !== branch && name !== base)
    const next = (name: string, lines: Line[]): Line[] => lines.length ? [{name, run: at => openMenu(name, at, [lines])}] : []
    openUnder(pressed, say('무엇과 견줄지'), [
      [row('all'), ...turns.toReversed().map(({seq, at}) => row('turn:' + seq, at && timeOf(at)))],
      branch ? [row('work', String(git?.work || '')), row('staged', String(git?.staged || ''))] : [],
      [...base && base !== branch ? [row('base:' + base)] : [],
        ...next(say('다른 브랜치와의 차이…'), others.map(name => ({...row('base:' + name, undefined, name), icon: 'branch'}))),
        ...next(say('커밋 하나…'), commits.map(({id, title}) => ({...row('commit:' + id, id, title || id), icon: 'commit'})))],
      next(say('되돌린 것 {n}개…', {n: undone?.undos.length ?? 0}), (undone?.undos ?? []).map(undo => ({name: undoName(undo), icon: 'undo', side: timeOf(undo.at) + ' · ' + say('되살리기'), run: () => bringBack(conversation, undo)}))),
    ])
  }
  return <div className="chead">
    <button type="button" className="qbtn" aria-haspopup="menu" aria-label={say('무엇과 견줄지: {name}', {name: rangeName(range)})} onClick={e => void ranges(e.currentTarget)}>{rangeName(range)}</button>
    <span className="csum">{!!files?.length && (seen ? <>{say('{n}개 중 {m}개 봄', {n: files.length, m: seen})}{' '}<Counts of={files}/></> : totals(files))}</span>
    {toggleTwo && <IconButton name="cols" label={two ? say('한 단으로 보기') : say('두 단으로 보기')} aria-pressed={two} onClick={toggleTwo}/>}
    <IconButton name="folders" label={tree ? say('폴더로 묶지 않기') : say('폴더로 묶기')} aria-pressed={tree} onClick={toggleTree}/>
    <IconButton name="more" label={say('변경 메뉴')} aria-haspopup="menu" onClick={e => openUnder(e.currentTarget, say('변경'), more)}/></div>
}
