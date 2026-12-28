import { byState, type Item } from './attention'
import { living, type Conversation, type LiveConversation } from './conversation'
import { modelLabel, sameModel } from './models'
import { say } from './text'

export const comparePath = (first: string) => '/compare/' + encodeURIComponent(first)
const modelsOf = ({answered, model}: LiveConversation) => answered?.length ? answered : [model]
export const modelOf = (chat: LiveConversation) => modelsOf(chat).map(m => {
  const name = modelLabel(m.model, m.provider)
  return sameModel(m, chat.model) ? name : name + ' (' + m.provider + ')'
}).join(', ')
export function effortOf(chat: LiveConversation) {
  const levels = modelsOf(chat).map(m => m.effort)
  return levels.every(level => level === levels[0]) ? levels[0] : levels.join(', ')
}
export const modelCount = (n: number) => say('모델 {n}개', {n})
export const conversationCount = (n: number) => say('대화 {n}개', {n})

const byNumber = (a: {id: string}, b: {id: string}) => Number(a.id.slice(2)) - Number(b.id.slice(2))
/** Those still here of the conversations that got the same words, in the order of their models. They go by the number of the first of
 * them. One that is left alone is a conversation like any other. */
export const comparedIn = (all: Conversation[], first = '') => first ? all.flatMap(c => living(c)?.worktree?.compared === first ? [living(c)!] : []).sort(byNumber) : []
/** The others that got the same words as this one. */
export const comparedWith = (all: Conversation[], one?: Conversation) => comparedIn(all, living(one)?.worktree?.compared).filter(c => c.id !== one!.id)

/** The rows of a list with one for all that got the same words, which shows what the most urgent of them does. */
export function folded(items: Item[]): Item[] {
  const groups = new Map<string, Item[]>()
  for (const item of items) {
    const first = item.chat?.worktree?.compared
    if (first) groups.set(first, [...groups.get(first) ?? [], item])
  }
  return items.flatMap(item => {
    const first = item.chat?.worktree?.compared, members = groups.get(first ?? '')?.sort(byNumber) ?? []
    if (!first || members.length < 2) return [item]
    // It stands where the first of them stood.
    return item === items.find(i => members.includes(i)) ? [together(first, members)] : []
  })
}

function together(first: string, members: Item[]): Item {
  const {id: _, ...lead} = members[0], urgent = members.toSorted((a, b) => byState(a.at, b.at))[0], {at} = urgent
  return {...lead, id: 'compare-' + first, members, chat: (members.find(m => m.chat!.pinned) ?? members.find(m => m.chat!.label) ?? members[0]).chat, kids: members.flatMap(m => m.kids),
    at: {...at, line: at.line && at.state !== 'seen' ? modelOf(urgent.chat!) + ' · ' + at.line : '', until: members.every(m => m.at.until) ? at.until : undefined}}
}

/** The conversations a row stands for. */
export const membersOf = (item: Item) => item.members ?? [item]
