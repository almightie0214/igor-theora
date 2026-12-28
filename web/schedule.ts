import type { UsageTotals } from './api'
import type { Target } from './ChatModel'
import { endReason, exceptionText, nothingToChange } from './api'
import { soon, timeOf } from './detail'
import { locale, say } from './text'

export const schedulesPath = '/now/schedules'
/** The address that also opens the window for a new one. */
export const newSchedulePath = schedulesPath + '#new'

/** When something runs by itself, by the clock of the PC that Theora runs on. */
export interface Every { unit: 'day' | 'weekday' | 'week' | 'minutes' | 'once'; clock?: string; /** From Sunday, 0. */ days?: number[]; minutes?: number; at?: string }
/** One turn of a schedule. item: the conversation or Task that it began. blocked: how many calls nobody was there to allow. */
export interface Run {
  id: number; at: string; result: keyof typeof results; reason?: string; /** The turns that were missed in a row. */ count: number
  item?: string; blocked: number; started_at: string; ended_at?: string; usage: UsageTotals; usage_error?: string
}
/** ask: it says body in a new conversation each time. task: it registers the Task of spec again and starts it. */
export interface Schedule {
  id: number; kind: 'ask' | 'task'; name: string; repo: string; body: string; model: Target; spec?: {title: string; outcome: string; base: string}
  every: Every; paused: boolean; /** Missing for one that is off or over. */ next?: string; runs: Run[]
}

export const intervals: Record<number, string> = {15: say('15분'), 30: say('30분'), 60: say('1시간'), 120: say('2시간'), 180: say('3시간'), 360: say('6시간'), 720: say('12시간')}
export const week = [1, 2, 3, 4, 5, 6, 0]
const short = new Intl.DateTimeFormat(locale, {weekday: 'short'})
/** The first of January 2023 was a Sunday. */
export const dayName = (day: number) => short.format(new Date(2023, 0, 1 + day))
const daysOf = ({days}: Every) => week.filter(day => days?.includes(day)).map(dayName).join('·')
const whole = (at: string) => new Date(at).toLocaleDateString(locale, {month: 'long', day: 'numeric', weekday: 'long'}) + ' ' + timeOf(at)

/** When it runs, for a column. */
export const briefly = (e: Every) => e.unit === 'day' ? say('매일 {at}', {at: e.clock!}) : e.unit === 'weekday' ? say('평일 {at}', {at: e.clock!}) : e.unit === 'week' ? say('매주 {days} {at}', {days: daysOf(e), at: e.clock!})
  : e.unit === 'minutes' ? say('{n}마다', {n: intervals[e.minutes!]}) : say('한 번 {when}', {when: soon(e.at!)})
/** The same in a whole sentence. */
export const inWords = (e: Every) => e.unit === 'day' ? say('날마다 {at}에 돕니다.', {at: e.clock!}) : e.unit === 'weekday' ? say('월요일부터 금요일까지 {at}에 돕니다.', {at: e.clock!})
  : e.unit === 'week' ? say('매주 {days}요일 {at}에 돕니다.', {days: daysOf(e), at: e.clock!}) : e.unit === 'minutes' ? say('{n}마다 돕니다.', {n: intervals[e.minutes!]}) : say('{when}에 한 번 돕니다.', {when: whole(e.at!)})
/** What a turn does and may do. */
export const readsOnly = say('차례마다 새 대화를 엽니다. 파일을 읽을 수만 있고, 고치거나 바깥에 보내지 못합니다.')
export const thenNext = (e: Every, next?: string) => e.unit === 'once' || !next ? '' : say('다음은 {when}입니다.', {when: whole(next)})

const results = {running: say('도는 중'), answered: say('답이 왔음'), nothing: say('볼 것 없음'), landed: say('반영됨'), unchanged: nothingToChange, stopped: say('멈춤#차례'), skipped: say('건너뜀'), missed: say('지남#차례'), failed: say('실패')}
export const outcome = ({result, reason, blocked, count}: Run) => [result === 'stopped' && reason ? endReason(reason) : results[result], blocked > 0 && say('막힌 일 {n}개', {n: blocked}),
  result === 'missed' ? say('PC가 잠들었거나 Theora가 꺼져 있었음') : result === 'landed' ? exceptionText(reason?.split(',')) : result !== 'stopped' && reason, count > 1 && say('{n}번#차례', {n: count})].filter(Boolean).join(' · ')
export const wentWrong = ({result, reason}: Run) => result === 'failed' || result === 'missed' || result === 'stopped' && !!reason && !['canceled', 'review_ready', 'discarded'].includes(reason)
