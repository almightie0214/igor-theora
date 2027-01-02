import { createContext, useContext, useLayoutEffect, useRef } from 'react'
import { inApp } from './Desktop'
import type { Shape } from './icons'
import type { Preferences } from './preferences'
import type { Found } from './SearchList'
import { say } from './text'

export const groups = {move: say('이동'), tabs: say('탭'), screen: say('화면'), panel: say('패널'), box: say('입력창'), card: say('카드')}

export interface Action {
  name: string
  /** The section of the shortcut list, which shows the ones with a key. */
  group: keyof typeof groups
  key?: string
  /** Another key in the Windows app, for one that a browser keeps to itself. The terminal keeps it unless it gives up both. */
  app?: string
  icon?: Shape
  /** A panel view: the panel's own lists show the bare name. */
  view?: true
  /** Also runs while a window covers the screen. */
  window?: true
  /** The terminal gives the key up, or both keys. */
  terminal?: true | 'both'
  /** The part of the screen that has the focus reads this key itself; the list only tells of it. */
  told?: true
  /** The key is this act's only while the focus is in this part of the screen; elsewhere it is the browser's. */
  only?: '.edit' | '.terminal-view' | '.otab.shell' | '[data-view=changes]'
}

/** Every act a person can start with a key or by name. The keys, their list, the find window, the slash menu and the
 * buttons' tooltips all read it. An act runs while the part of the screen that does it is there: see useActions. */
const table = {
  voice: {name: say('음성 모드'), group: 'screen', key: 'Alt+V', icon: 'mic'},
  dictate: {name: say('받아쓰기'), group: 'box', key: 'Ctrl+Shift+Space', icon: 'mic'},
  find: {name: say('찾기'), group: 'move', key: 'Ctrl+K', icon: 'search', window: true},
  findFile: {name: say('파일 찾기'), group: 'move', key: 'Ctrl+P', icon: 'file', window: true},
  findAction: {name: say('동작 찾기'), group: 'move', key: 'Ctrl+Shift+P', window: true},
  project: {name: say('프로젝트 찾기'), group: 'move', key: 'Ctrl+O', icon: 'folder', window: true},
  newChat: {name: say('새 대화'), group: 'move', key: 'Ctrl+Shift+O', icon: 'newc'},
  next: {name: say('다음 확인할 대화로'), group: 'move', key: 'Alt+N', icon: 'next', terminal: true},
  prevChat: {name: say('이전 대화'), group: 'move', key: 'Alt+Up', icon: 'up'},
  nextChat: {name: say('다음 대화'), group: 'move', key: 'Alt+Down', icon: 'down'},
  findHere: {name: say('대화에서 찾기'), group: 'move', key: 'Ctrl+F', icon: 'search'},
  prevWord: {name: say('이전 내 메시지'), group: 'move', key: 'Alt+PageUp', icon: 'up'},
  nextWord: {name: say('다음 내 메시지'), group: 'move', key: 'Alt+PageDown', icon: 'down'},
  nextArea: {name: say('다음 화면 영역'), group: 'move', key: 'F6', terminal: true},
  prevArea: {name: say('이전 화면 영역'), group: 'move', key: 'Shift+F6', terminal: true},
  rename: {name: say('대화 이름 바꾸기'), group: 'move', key: 'F2', icon: 'pencil'},
  unsettle: {name: say('확인 필요로 바꾸기'), group: 'move', icon: 'unread'},
  snooze: {name: say('나중에 다시 보기'), group: 'move', icon: 'alarm'},
  copyLink: {name: say('대화 주소 복사'), group: 'move', icon: 'link'},
  save: {name: say('마크다운으로 저장'), group: 'move', icon: 'export'},
  archive: {name: say('이 대화 보관'), group: 'move', icon: 'archive'},
  newTab: {name: say('새 탭'), group: 'tabs', key: 'Alt+T', app: 'Ctrl+T', icon: 'plus', terminal: true},
  closeTab: {name: say('탭 닫기'), group: 'tabs', key: 'Alt+W', app: 'Ctrl+W', icon: 'close', terminal: true},
  reopenTab: {name: say('닫은 탭 다시 열기'), group: 'tabs', key: 'Alt+Shift+T', app: 'Ctrl+Shift+T', icon: 'undo', terminal: true},
  lastChat: {name: say('직전 대화로'), group: 'tabs', key: 'Alt+`', app: 'Ctrl+Tab', icon: 'swap', terminal: 'both'},
  nthTab: {name: say('몇 번째 탭으로'), group: 'tabs', app: 'Ctrl+1~9', told: true},
  now: {name: say('현황 여닫기'), group: 'screen', key: 'Alt+0', icon: 'canvas', terminal: true},
  split: {name: say('나란히 보기 여닫기'), group: 'screen', key: 'Ctrl+\\', icon: 'cols'},
  otherSide: {name: say('다른 쪽으로'), group: 'screen', key: 'Alt+\\', icon: 'cols', terminal: true},
  focus: {name: say('집중 보기'), group: 'screen', key: 'Alt+Z', icon: 'focus', terminal: true},
  side: {name: say('옆 막대 여닫기'), group: 'screen', key: 'Ctrl+B', icon: 'side'},
  allSteps: {name: say('작업 과정 모두 펼치기'), group: 'screen', key: 'Ctrl+D', icon: 'rows'},
  archived: {name: say('보관함'), group: 'screen', icon: 'archive'},
  schedules: {name: say('예약 보기'), group: 'screen', icon: 'record'},
  newSchedule: {name: say('새 예약'), group: 'screen', icon: 'plus'},
  stars: {name: say('별표한 메시지'), group: 'screen', icon: 'star'},
  zoomIn: {name: say('화면 크게'), group: 'screen', app: 'Ctrl+=', icon: 'plus', terminal: 'both', window: true},
  zoomOut: {name: say('화면 작게'), group: 'screen', app: 'Ctrl+-', icon: 'minus', terminal: 'both', window: true},
  zoomReset: {name: say('화면 원래 크기로'), group: 'screen', app: 'Ctrl+0', terminal: 'both', window: true},
  settings: {name: say('설정'), group: 'screen', key: 'Ctrl+,', icon: 'gear', window: true},
  notices: {name: say('알림 설정'), group: 'screen', icon: 'bell'},
  keys: {name: say('단축키'), group: 'screen', key: 'Ctrl+/', icon: 'help', window: true},
  guide: {name: say('사용 안내'), group: 'screen', icon: 'book', window: true},
  hide: {name: say('화면 공유용으로 가리기'), group: 'screen', icon: 'eyeOff', window: true},
  recheck: {name: say('한도 다시 조회'), group: 'screen', icon: 'refresh'},
  copyAnswer: {name: say('마지막 답 복사'), group: 'screen', icon: 'copy'},
  panel: {name: say('패널 여닫기'), group: 'panel', key: 'Ctrl+J', icon: 'panel'},
  bigPanel: {name: say('패널 넓히기'), group: 'panel', key: 'Alt+J', icon: 'max', terminal: true},
  newItem: {name: say('새 패널 탭'), group: 'panel', key: 'Alt+P', icon: 'plus', terminal: true},
  nextItem: {name: say('다음 패널 탭'), group: 'panel', key: 'Alt+.', icon: 'arrow', terminal: true},
  prevItem: {name: say('이전 패널 탭'), group: 'panel', key: 'Alt+,', icon: 'back', terminal: true},
  agents: {name: say('관계도'), group: 'panel', key: 'Alt+1', icon: 'graph', view: true, terminal: true},
  changes: {name: say('변경'), group: 'panel', key: 'Alt+2', icon: 'changes', view: true, terminal: true},
  canvas: {name: say('캔버스'), group: 'panel', key: 'Alt+3', icon: 'canvas', view: true, terminal: true},
  terminal: {name: say('터미널'), group: 'panel', key: 'Alt+4', icon: 'term', view: true, terminal: true},
  todos: {name: say('할 일'), group: 'panel', key: 'Alt+5', icon: 'todo', view: true, terminal: true},
  files: {name: say('파일'), group: 'panel', key: 'Alt+6', icon: 'file', view: true, terminal: true},
  time: {name: say('걸린 시간'), group: 'panel', icon: 'record', view: true},
  browser: {name: say('브라우저'), group: 'panel', key: 'Alt+7', icon: 'globe', view: true, terminal: true},
  pr: {name: 'PR', group: 'panel', icon: 'pr', view: true},
  github: {name: 'GitHub', group: 'panel', icon: 'pr', view: true},
  question: {name: say('곁질문'), group: 'panel', key: 'Alt+Q', icon: 'ask', terminal: true},
  findText: {name: say('전체 글 찾기'), group: 'panel', key: 'Ctrl+Shift+F', icon: 'search'},
  findChange: {name: say('변경에서 찾기'), group: 'panel', key: 'Ctrl+F', icon: 'search', only: '[data-view=changes]'},
  nextHunk: {name: say('다음 바뀐 자리'), group: 'panel', key: 'Alt+]', icon: 'down'},
  prevHunk: {name: say('이전 바뀐 자리'), group: 'panel', key: 'Alt+[', icon: 'up'},
  toggleTerminal: {name: say('터미널 여닫기'), group: 'panel', key: 'Ctrl+`', icon: 'term', terminal: true},
  newTerminal: {name: say('새 터미널'), group: 'panel', icon: 'term'},
  renameTerminal: {name: say('터미널 이름 바꾸기'), group: 'panel', key: 'F2', icon: 'pencil', only: '.otab.shell'},
  findOutput: {name: say('터미널에서 찾기'), group: 'panel', key: 'Ctrl+F', icon: 'search', terminal: true, only: '.terminal-view'},
  box: {name: say('입력창으로 가기'), group: 'box', key: 'Ctrl+I', icon: 'pencil'},
  send: {name: say('보내기'), group: 'box', key: 'Enter', told: true},
  later: {name: say('끝나면 전달'), group: 'box', key: 'Ctrl+Enter', told: true},
  stay: {name: say('보내고 여기 남기'), group: 'box', key: 'Ctrl+Enter', told: true},
  newline: {name: say('줄바꿈#입력'), group: 'box', key: 'Shift+Enter', told: true},
  stop: {name: say('응답 멈춤'), group: 'box', key: 'Esc', icon: 'stop'},
  past: {name: say('지난 말 찾기'), group: 'box', key: 'Ctrl+R', icon: 'undo', only: '.edit'},
  rewind: {name: say('앞의 말로 되감기'), group: 'box', key: 'Alt+U', icon: 'rewind'},
  pack: {name: say('지금 압축'), group: 'box', icon: 'fold'},
  carry: {name: say('새 대화로 이어받기'), group: 'box', icon: 'arrow'},
  fresh: {name: say('맥락만 새로 시작'), group: 'box', icon: 'newc'},
  learn: {name: say('배운 것 기억에 남기기'), group: 'box', icon: 'book'},
  skill: {name: say('스킬로 만들기'), group: 'box', icon: 'puzzle'},
  aside: {name: say('쓰던 글 치워 두기'), group: 'box', key: 'Ctrl+S', icon: 'stash', only: '.edit'},
  wide: {name: say('입력창 넓히기'), group: 'box', key: 'Ctrl+E', icon: 'max'},
  quote: {name: say('고른 글 인용'), group: 'box', key: "Ctrl+'", icon: 'quote', terminal: true},
  pull: {name: say('프로젝트 폴더로 가져오기'), group: 'box', icon: 'arrow'},
  mode: {name: say('권한 모드 바꾸기'), group: 'box', key: 'Shift+Tab', icon: 'shield', only: '.edit'},
  plan: {name: say('계획 모드'), group: 'box', icon: 'plan'},
  compare: {name: say('여러 모델로 비교'), group: 'box', icon: 'cols'},
  model: {name: say('모델 고르기'), group: 'box', key: 'Ctrl+Shift+M', icon: 'cube'},
  effort: {name: say('추론 수준 바꾸기'), group: 'box', key: 'Ctrl+Shift+E', icon: 'sliders'},
  run: {name: say('첫 글자로 쓰면 터미널에서 실행'), group: 'box', key: '!', told: true},
  order: {name: say('기다리는 말의 순서 (그 줄에서)'), group: 'box', key: 'Alt+↑↓', told: true},
  pick: {name: say('선택지 고르기'), group: 'card', key: '1~9', told: true},
  answer: {name: say('고른 것 보내기'), group: 'card', key: 'Enter', told: true},
  approve: {name: say('계획 승인'), group: 'card', key: 'Enter', told: true},
  refuse: {name: say('거부 이유 적기'), group: 'card', key: 'Esc', told: true},
} satisfies Record<string, Action>
export type ActionId = keyof typeof table
export const actions: Record<ActionId, Action> = table
export const actionIds = Object.keys(table) as ActionId[]
export const actionName = ({name, view}: Action) => view ? say('{name} 보기', {name}) : name

/** The overview lies over this part of the screen, which takes no keys and offers nothing until it is in sight again. */
export const Under = createContext(false)

const running = new Map<ActionId, (e?: KeyboardEvent) => void>()

/** The part of the screen that calls this does these acts while it is there. One it cannot do now is left empty.
 * One that was started with a key gets the event. */
export function useActions(handlers: Partial<Record<ActionId, ((e?: KeyboardEvent) => void) | false | '' | undefined>>) {
  const under = useContext(Under)
  useLayoutEffect(() => {
    if (under) return
    const mine = (Object.entries(handlers) as [ActionId, ((e?: KeyboardEvent) => void) | false][]).filter(([, run]) => run) as [ActionId, (e?: KeyboardEvent) => void][]
    for (const [id, run] of mine) running.set(id, run)
    return () => { for (const [id, run] of mine) if (running.get(id) === run) running.delete(id) }
  })
}
export const act = (id: ActionId, e?: KeyboardEvent) => running.get(id)?.(e)
/** What the find window and the slash menu can offer now. */
export const available = () => actionIds.filter(id => running.has(id))

/** The card that takes the keys, and when it came into sight. */
let card: {take: (key: string) => boolean; since: number} | undefined
/** The card over the message box answers to plain keys while nothing is typed: 1 to 9, Enter, Tab and Escape.
 * It says whether it did something with the key. */
export function useCardKeys(take: (key: string) => boolean) {
  const under = useContext(Under)
  // Each card has its own time: the same request can have one in the overview and one in the conversation underneath.
  const since = useRef<number>(undefined)
  useLayoutEffect(() => {
    // A card that comes back into sight is new to the person's hands.
    if (under) { since.current = undefined; return }
    const mine = card = {take, since: since.current ??= performance.now()}
    return () => { if (card === mine) card = undefined }
  })
}
function forCard(e: KeyboardEvent) {
  const at = e.target as HTMLElement
  const box = at.closest?.('.edit'), side = at.closest?.('.main')
  // The words of the side in use: keys typed there must never answer the card of the other.
  const typed = document.querySelector<HTMLTextAreaElement>('main:not([inert]) .main.on .edit textarea, .overview:not([inert]) .edit textarea')
  // Comments go to the assistant like words, but for those on the plan that the card asks about: they go with the answer.
  const words = typed?.value || typed?.closest('.cbox')?.querySelector('[data-words]')
  // A key pressed for something else as the card came must not answer it.
  if (!card || e.repeat || performance.now() - card.since < 400 || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || covered() || side && !side.matches('.on,.overview')) return false
  // A key belongs to what has the focus. The card answers to it only from the card itself, its message box, the row it was
  // opened under, or a part of the screen that does nothing with keys. Escape has already been offered to the rest.
  if (e.key !== 'Escape' && !box && at !== document.body && !at.matches?.('.main,.chat,.nr.open') && !at.closest?.('.ask-card')) return false
  if (words || !box && at.closest?.('input,textarea,select,.term,[popover]')) return false
  // Outside the message box Tab moves the focus, and a button that has it does what it says.
  if (!box && (e.key === 'Tab' || e.key === 'Enter' && at.closest?.('button,a,summary'))) return false
  if (!card.take(/^(?:Digit|Numpad)([1-9])$/.exec(e.code)?.[1] ?? e.key)) return false
  e.preventDefault()
  e.stopPropagation()
  return true
}

const offers = new Set<() => Found[]>()
/** Choices the find window offers by name, such as every model. They are not acts: each would need a name of its own. */
export function useOffers(list: () => Found[]) {
  const under = useContext(Under)
  useLayoutEffect(() => {
    if (under) return
    offers.add(list)
    return () => { offers.delete(list) }
  })
}
export const offered = () => [...offers].flatMap(list => list())

const mac = /Mac/.test(navigator.platform)
const shown: Record<string, string> = {'=': '+', '-': '−', Up: '↑', Down: '↓', PageUp: 'PgUp', PageDown: 'PgDn', ...mac ? {Ctrl: '⌘'} : {}}
const parts = (key: string) => key.split('+').map(part => shown[part] || part)
export const Keys = ({of}: {of: string}) => <span className="keys">{parts(of).map(part => <kbd key={part}>{part}</kbd>)}</span>

/** The keys the person gave to acts, empty for none. One without a choice has the key of the list above. */
export type KeyChoices = Partial<Record<ActionId, Pick<Action, 'key' | 'app'>>>
let chosen: KeyChoices = {}
/** The tooltips and the lists read the keys as they are drawn, so this comes before them. */
export const useKeys = (choices: KeyChoices) => { chosen = choices }
/** Both keys of an act: a key that is its own everywhere takes the place of the one it had in the app alone. */
export function keysOf(id: ActionId): Pick<Action, 'key' | 'app'> {
  const {key, app} = actions[id], own = chosen[id]
  return {key: own?.key ?? key, app: own?.app ?? (own?.key === undefined ? app : undefined)}
}
/** The key that works where the page is shown. */
export const keyNow = (id: ActionId) => inApp() && keysOf(id).app || keysOf(id).key || ''
/** A button's tooltip: what it does and the key that does the same. */
export const tip = (label: string, id: ActionId, key = keyNow(id)) => key ? label + ' · ' + keyName(key) : label
export const keyName = (key: string, join = '+') => parts(key).join(join)
export const keyOf = (id: ActionId, join?: string) => keyName(keyNow(id), join)

const ctrlEnter: Partial<Record<ActionId, string>> = {send: 'Ctrl+Enter', later: 'Ctrl+Shift+Enter', stay: 'Ctrl+Shift+Enter', newline: 'Enter'}
/** An act's key, where the ones that send follow the person's choice. */
export const keyFor = (id: ActionId, send: Preferences['send']) => send === 'ctrl-enter' && ctrlEnter[id] || keyNow(id)

const symbols: Record<string, string> = {Backquote: '`', Comma: ',', Period: '.', Slash: '/', Quote: "'", Backslash: '\\', BracketLeft: '[', BracketRight: ']', Escape: 'Esc', Equal: '=', Minus: '-', NumpadAdd: '=', NumpadSubtract: '-', Numpad0: '0'}
// The place of the key, not the letter it types: a Korean layout types another letter with the same key.
// The plus stands over the equals sign, and Ctrl with either means the same.
export const pressed = (e: KeyboardEvent) => [(e.ctrlKey || e.metaKey) && 'Ctrl', e.altKey && 'Alt', e.shiftKey && e.code !== 'Equal' && 'Shift',
  symbols[e.code] ?? e.code.replace(/^(Key|Digit|Arrow)/, '')].filter(Boolean).join('+')
const places = Object.fromEntries(Object.entries(symbols).filter(([code]) => !code.startsWith('Numpad')).map(([code, symbol]) => [symbol, code]))
/** A key by its place on the keyboard instead: Alt+Backquote. */
export const placeOfKey = (key: string) => key.replace(/[^+]+$/, last => places[last] ?? (/^[A-Z]$/.test(last) ? 'Key' : /^\d$/.test(last) ? 'Digit' : /^(Up|Down|Left|Right)$/.test(last) ? 'Arrow' : '') + last)
const covered = () => !!document.querySelector('dialog[open]')

let holder: ((e: KeyboardEvent) => unknown) | undefined
/** While a part of the screen gives this, every key is its own but those it answers false to: a list that is open as long as a key is held, or a setting that takes the next key. */
export function useHeldKeys(take?: (e: KeyboardEvent) => unknown) {
  useLayoutEffect(() => {
    if (!take) return
    holder = take
    return () => { if (holder === take) holder = undefined }
  })
}

/** The console's one key listener. */
export function listenKeys() {
  // These come before the rest of the page: the terminal would send most of them to its shell.
  function press(e: KeyboardEvent) {
    if (holder && holder(e) !== false) {
      e.preventDefault()
      return e.stopPropagation()
    }
    if (e.isComposing || e.keyCode === 229 || e.key === 'Escape') return
    const at = e.target as Element
    const typing = at.closest?.('input,textarea,select')
    const key = pressed(e)
    // A part of the screen has the first say on a key.
    const mine = actionIds.filter(id => !actions[id].told && (keysOf(id).key === key || keysOf(id).app === key && inApp()) && (!actions[id].only || at.closest?.(actions[id].only)))
    const id = e.key === '?' && !typing ? 'keys' : mine.find(id => actions[id].only) ?? mine[0]
    if (!id) forCard(e)
    // A control that names the key as its own gets it, as a reorder handle does.
    if (!id || at.getAttribute?.('aria-keyshortcuts')?.replaceAll('Arrow', '').split(' ').includes(key)) return
    const action = actions[id]
    if (at.closest?.('.term,.page-screen') && !(action.terminal && action.app !== key || action.terminal === 'both') || !action.window && covered() || id === 'findHere' && !running.has(id)) return
    // One the screen cannot do now still keeps the browser from printing or opening its own list. Only its search helps where no conversation is open.
    e.preventDefault()
    e.stopPropagation()
    if (e.repeat) return
    const focused = document.activeElement !== document.body
    act(id, e)
    // What closed or left the screen had the focus: typing goes on in the message box.
    if (focused) requestAnimationFrame(() => {
      const now = document.activeElement
      if (!covered() && (!now || now === document.body || now.closest('[inert]'))) act('box')
    })
  }
  // Escape comes last: whatever floats over the page closes on it first and says so.
  function escape(e: KeyboardEvent) {
    if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing || e.keyCode === 229 || e.repeat || covered()) return
    if ((e.target as Element).closest?.('.term,.page-screen,select') || forCard(e) || !running.has('stop')) return
    e.preventDefault()
    act('stop')
  }
  window.addEventListener('keydown', press, true)
  window.addEventListener('keydown', escape)
  return () => {
    window.removeEventListener('keydown', press, true)
    window.removeEventListener('keydown', escape)
  }
}
