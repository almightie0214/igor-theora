import { projectName, type Project } from './api'
import { byLatest, states, type Attention, type Item } from './attention'
import type { Preferences } from './preferences'
import { say } from './text'

export interface Section {
  key: string; name: string; items: Item[]
  /** A new conversation can start in it. */
  repo?: string
  /** The person puts its rows in order. */
  own?: boolean
  label?: number
}

const repoOf = (i: Item) => i.chat!.playground ? '' : i.repo
const days: [string, number][] = [[say('오늘'), 0], [say('어제'), 1], [say('지난 7일'), 7], [say('더 오래됨'), Infinity]]

// What the person has not put anywhere yet comes after, in the order it came.
const inPlace = (items: Item[]) => items.toSorted((a, b) => (a.chat!.place ?? 1e9) - (b.chat!.place ?? 1e9))

/** The parts of the list beside the screens: what is pinned, then the rest by what the person chose. Each keeps the order the items come in, but for dates and what the person put in order. */
export function sections(chats: Item[], group: Preferences['group'], projects: Project[], at: (item: Item) => Attention): Section[] {
  const rest = chats.filter(i => !i.chat!.pinned)
  const parts: Section[] = [{key: 'pins', name: say('고정됨'), items: inPlace(chats.filter(i => i.chat!.pinned)), own: true}]
  if (group === 'project') {
    const known = projects.map(p => p.repo)
    for (const repo of new Set([...known.filter(Boolean), ...rest.map(repoOf).filter(Boolean), '']))
      parts.push({key: 'project:' + repo, name: projectName(projects, repo), items: rest.filter(i => repoOf(i) === repo), repo})
  } else if (group === 'date') {
    const midnight = new Date().setHours(0, 0, 0, 0)
    // Days since the last change, by the calendar: 0 is today.
    const age = (i: Item) => Math.max(0, Math.ceil((midnight - Date.parse(at(i).since ?? i.chat!.active_at)) / 864e5))
    days.forEach(([name, upTo], n) => parts.push({key: 'date:' + n, name,
      items: rest.filter(i => age(i) <= upTo && (!n || age(i) > days[n - 1][1])).sort((a, b) => byLatest(at(a), at(b)))}))
  } else if (group === 'state') {
    for (const state of ['wait', 'work', 'seen'] as const) parts.push({key: 'state:' + state, name: states[state], items: rest.filter(i => at(i).state === state)})
  } else if (group === 'label') {
    const labels = new Map(rest.flatMap(({chat}) => chat!.label ? [[chat!.label.id, chat!.label.name]] : []))
    for (const [label, name] of [...labels].sort(([a], [b]) => a - b)) parts.push({key: 'label:' + label, name, items: inPlace(rest.filter(i => i.chat!.label?.id === label)), own: true, label})
    parts.push({key: 'label:0', name: say('꼬리표 없음'), items: rest.filter(i => !i.chat!.label)})
  } else parts.push({key: 'all', name: say('대화'), items: rest})
  return parts.filter(p => p.items.length)
}
