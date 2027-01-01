import { createContext, use, useCallback, useEffect, useMemo, useState } from 'react'
import type { KeyChoices } from './actions'
import { errorText, request } from './api'
import type { Editor } from './open'
import type { NoticeKind } from './sound'
import { language, say } from './text'
import type { Mode } from './theme'
import { useRead } from './useRead'

export type Accent = 'blue' | 'teal' | 'green' | 'violet' | 'pink' | 'orange'
export interface VoiceSettings { source?: '' | 'managed' | 'custom'; managed_model?: string; speak_reply?: boolean; speaker?: string; wake_word?: string; url?: string; model?: string; language?: string; silence_ms?: number; announce_alert?: boolean }
/** What the person chose for the screens, the same on every device. */
export interface Preferences {
  voice?: VoiceSettings
  theme: Mode; language: string; favorites: string[]
  /** The colour of what is chosen or can be pressed, and the pair that marks added and removed lines. */
  accent: Accent; diff: 'green' | 'blue'
  /** What the list beside the screens groups conversations by, and what stands under each title. */
  group: 'none' | 'project' | 'date' | 'state' | 'label'; rows: ('line' | 'proj' | 'branch' | 'stat')[]
  /** The keys the person gave to acts. */
  keys: KeyChoices
  send: 'enter' | 'ctrl-enter'; reveal: 'letter' | 'word' | 'paragraph'; smooth: boolean; wrap: boolean
  /** What tells the person outside the screen: a notice of the system, a sound of the console. */
  notify: Record<NoticeKind, {notice: boolean; sound: boolean}>
  /** Notices only while the console is not in front, or always. */
  notify_when: 'back' | 'always'
  /** Notices carry the name and the line of the conversation. */
  notify_words: boolean
  /** When a notice counts what waits and what ended, as 09:00; empty never. */
  daily: string
  /** Once a card is answered in its conversation: stay there or go to the next that waits. */
  after_answer: 'stay' | 'next'
  /** Days unopened until a conversation or Task is archived; 0 never. */
  archive_after: 0 | 7 | 14 | 30
  /** Days archived until it is deleted; 0 never. */
  delete_after: 0 | 30 | 90 | 365
  /** While something is at work the PC does not fall asleep. */
  awake: 'power' | 'always' | 'never'
  /** Words carry the name of the file in front in the panel, and the lines in sight. */
  looking: boolean
  /** The editor that opens text outside the console, by its id; none is the first there is. */
  editor: string
  /** The shell a new terminal starts, by its id; none is the first there is. */
  shell: string
  /** What a turn did: only its answer, one line, or all of it. */
  work: 'answer' | 'line' | 'open'
  /** Summaries of the model's thinking. Hidden ones are not asked for. */
  think: 'hide' | 'fold' | 'open'
}
export const workLevels: [Preferences['work'], string][] = [['answer', say('답만')], ['line', say('한 줄로')], ['open', say('펼침')]]
interface Saved extends Preferences { languages: {id: string; name: string}[]; /** What this computer opens files with. */ editors: Editor[]; programs: string[]; shells: {id: string; name: string}[] }

// The server writes the theme and the colours into the page, so the first paint has them. Without a theme the page follows the system.
const {classList: page, dataset: colours} = document.documentElement
const first: Saved = {theme: page.contains('dark') ? 'dark' : page.contains('light') ? 'light' : 'system', language, languages: [],
  accent: colours.accent as Accent ?? 'blue', diff: colours.diff as Saved['diff'] ?? 'green',
  group: 'none', rows: [], favorites: [], keys: {}, send: 'enter', reveal: 'word', smooth: true, wrap: false, work: 'line', think: 'fold',
  notify: {ask: {notice: true, sound: false}, done: {notice: true, sound: false}}, notify_when: 'back', notify_words: true, daily: '', after_answer: 'stay', archive_after: 7, delete_after: 0, awake: 'power', looking: true, editor: '', editors: [], programs: [], shell: '', shells: []}

export function useSavedPreferences(version: number) {
  const read = useRead<Saved>('/api/settings/console', version)
  const [values, setValues] = useState(first)
  const [failure, setFailure] = useState('')
  useEffect(() => { if (read?.data) setValues(read.data) }, [read?.data])
  // The page's sentences are fixed when it loads, so a language chosen here or on another device loads it again.
  useEffect(() => { if (values.language !== language) location.reload() }, [values.language])
  // The screen changes at once; what the server could not save goes back.
  const save = useCallback(async (change: Partial<Preferences>) => {
    setFailure('')
    if (!change.language) setValues(v => ({...v, ...change}))
    try { setValues(await request<Saved>('/api/settings/console', change, undefined, 'PUT')) }
    catch (e) {
      setFailure(errorText(e))
      setValues(read?.data ?? first)
    }
  }, [read?.data])
  const error = failure || read?.error || ''
  return useMemo(() => ({...values, error, save}), [values, error, save])
}

export const PreferencesContext = createContext<ReturnType<typeof useSavedPreferences>>({...first, error: '', save: async () => {}})
export const usePreferences = () => use(PreferencesContext)
