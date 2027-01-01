import { useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request } from './api'
import { downloadText } from './download'
import type { Price } from './Prices'
import { Setting } from './Setting'
import { settingRows, type SettingId } from './settingRows'
import { say } from './text'
import { toast, toastFailure } from './Toast'

/** One thing that a file has. changes: the settings or roles that would be others than now. held: why it does not come in. */
interface Line {
  id: string; kind: 'console' | 'provider' | 'roles' | 'price' | 'mcp' | 'memory'; name?: string; changes?: string[]
  runs?: string; price?: Price; size?: number; incomplete?: boolean; held?: string
}
/** A line that did not come in or go back. */
interface Left { kind: Line['kind']; name?: string; error: string }
const goes = [say('화면 설정과 단축키'), say('역할마다 쓸 모델, 회사 순서와 주력 모델, 켜고 끈 모델'), say('단가'), say('사용자 지정 제공자'), say('MCP 서버'), say('사용자 기억 (적힌 그대로)')]
const stays = [say('계정과 키, 권한 규칙, 폰 알림 등록'), say('MCP 서버의 환경 변수 값과 토큰'), say('명령에서 프로그램의 폴더와 인자 (옵션과 패키지의 이름은 들어감)'), say('주소에서 서버 이름 뒤의 것 (/v1, /mcp 같은 흔한 경로는 들어감)'),
  say('이 PC에만 맞는 것: 즐겨찾기한 폴더, 편집기와 셸, 보관본 지우기')]
const kinds: Record<Line['kind'], string> = {console: say('화면 설정과 단축키'), provider: say('사용자 지정 제공자'), roles: say('역할마다 쓸 모델'), price: say('단가'), mcp: say('MCP 서버'), memory: say('사용자 기억')}
const roles: Record<string, string> = {assistant: say('대화 대체'), alone: say('대화 대체'), orchestrator: say('설계'), implementer: say('구현'), reviewer: say('검토'), reader: say('읽기#역할'), judge: say('판정#역할'), unused: say('쓰지 않는 모델'), used: say('켜 둔 이전 버전'), auto: say('회사 순서와 주력 모델')}
/** The settings by their names in the file. Those without a line of their own have a name here. */
const ids: Record<string, SettingId> = {theme: 'theme', accent: 'accent', diff: 'diff', language: 'language', send: 'send', after_answer: 'afterAnswer', work: 'work', think: 'think', reveal: 'reveal', smooth: 'smooth', wrap: 'wrap',
  archive_after: 'archiveAfter', awake: 'awake', notify: 'notifyKinds', notify_when: 'notifyWhen', notify_words: 'notifyWords', daily: 'daily', keys: 'keys'}
const others: Record<string, string> = {group: say('옆 막대를 묶는 기준'), rows: say('옆 막대에 보일 것'), looking: say('보고 있는 파일 알리기')}

/** Names the lines under each reason once. */
const reasons = (left: Left[]) => [...new Set(left.map(l => l.error))].map(error =>
  left.filter(l => l.error === error).map(l => kinds[l.kind] + (l.name ? ' ' + l.name : '')).join(', ') + ': ' + error).join(' · ')

function does({kind, changes = [], runs, price, size = 0, incomplete}: Line) {
  if (kind === 'console') return [say('바꿈'), changes.map(name => ids[name] ? settingRows[ids[name]].name : others[name] ?? name).join(', ')]
  if (kind === 'roles') return [say('바꿈'), [...new Set(changes.map(name => roles[name] ?? name))].join(', ')]
  if (kind === 'memory') return [say('지금 글 아래에 붙임'), say('{n}자', {n: size.toLocaleString()})]
  return [say('더함'), price ? say('입력 {i} · 출력 {o}', {i: '$' + price.input, o: '$' + price.output}) : runs, incomplete && say('빠진 칸을 채워야 함')]
}

/** Gives this PC's settings as a file and takes them from one. */
export function MoveSetting() {
  const [giving, setGiving] = useState(false), [file, setFile] = useState<{name: string; text: string; lines: Line[]}>(), pick = useRef<HTMLInputElement>(null)
  async function read(chosen?: File) {
    if (!chosen) return
    try {
      const text = await chosen.text()
      setFile({name: chosen.name, text, lines: (await request<{lines: Line[]}>('/api/settings/moved/look', {text})).lines})
    } catch (e) { toastFailure(e) }
  }
  return <>
    <Setting of="move"><span className="s-end"><button type="button" className="btn" onClick={() => setGiving(true)}>{say('내보내기')}</button>
      <button type="button" className="btn" onClick={() => pick.current!.click()}>{say('가져오기')}</button></span></Setting>
    <input ref={pick} type="file" accept=".json,application/json" hidden onChange={e => { void read(e.target.files?.[0]); e.target.value = '' }}/>
    {giving && <Give close={() => setGiving(false)}/>}
    {file && <Take {...file} close={() => setFile(undefined)}/>}
  </>
}

/** Tells what the file holds before the person has it. */
function Give({close}: {close: () => void}) {
  const [error, setError] = useState(''), title = say('설정 내보내기')
  async function save() {
    try {
      downloadText('theora-settings-' + new Date().toLocaleDateString('sv') + '.json', JSON.stringify(await request('/api/settings/moved'), null, 2) + '\n', 'application/json')
      close()
    } catch (e) { setError(errorText(e)) }
  }
  return <Dialog isOpen width={440} className="mdlg" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2></header>
    <div className="mb"><h3>{say('들어가는 것')}</h3><ul className="s-list">{goes.map(name => <li key={name}>{name}</li>)}</ul>
      <h3>{say('들어가지 않는 것')}</h3><ul className="s-list">{stays.map(name => <li key={name}>{name}</li>)}</ul>
      {error && <pre className="errt"><span className="e">{error}</span></pre>}</div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button><button type="button" className="btn primary" onClick={() => void save()}>{say('파일로 받기')}</button></footer>
  </Dialog>
}

/** Takes back an import. What someone changed since then stays, and the person hears what. */
async function takeBack(id: string) {
  const {left} = await request<{left: Left[]}>('/api/settings/moved/return', {import: id})
  if (left.length) toastFailure(say('되돌리지 않은 것 {n}가지 · {why}', {n: left.length, why: reasons(left)}))
}

/** Shows what a file has and what each would do. Nothing changes before the person says so. */
function Take({name, text, lines, close}: {name: string; text: string; lines: Line[]; close: () => void}) {
  // The words of a person are added to only when they ask for it.
  const [picked, setPicked] = useState(() => new Set(lines.filter(l => !l.held && l.kind !== 'memory').map(l => l.id))), [busy, setBusy] = useState(false), title = say('설정 가져오기')
  async function take() {
    setBusy(true)
    try {
      const {done, left, import: id} = await request<{done: number; left: Left[]; import?: string}>('/api/settings/moved', {text, take: [...picked]})
      close()
      toast(left.length ? say('설정 {n}가지를 가져왔습니다. 가져오지 못한 것 {m}가지 · {why}', {n: done, m: left.length, why: reasons(left)}) : say('설정 {n}가지를 가져왔습니다', {n: done}), id ? () => takeBack(id) : undefined)
    } catch (e) { toastFailure(e); setBusy(false) }
  }
  return <Dialog isOpen width={640} className="mdlg" aria-label={title} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{title}</h2></header>
    <div className="mb"><p className="dim">{name}</p>
      <div className="mtool">{lines.map(l => <label key={l.id} className={l.held ? 'off' : ''}><input type="checkbox" disabled={!!l.held} checked={!l.held && picked.has(l.id)} onChange={e => {
        const next = new Set(picked)
        if (e.target.checked) next.add(l.id); else next.delete(l.id)
        setPicked(next)
      }}/><span>{kinds[l.kind]}{l.name && ' ' + l.name}<small>{l.held ?? does(l).filter(Boolean).join(' · ')}</small></span></label>)}</div>
      {!lines.length && <p>{say('파일에 설정이 없습니다')}</p>}
      {lines.some(l => l.kind === 'mcp' && !l.held) && <p className="dim">{say('MCP 서버는 꺼진 채로 들어옵니다. 실행할 명령을 보고 켜세요.')}</p>}</div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button><button type="button" className="btn primary" disabled={busy || !picked.size} onClick={() => void take()}>{say('가져오기')}</button></footer>
  </Dialog>
}
