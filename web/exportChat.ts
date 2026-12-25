import { conversationEndpoint, request } from './api'
import { decisions, type Item, type Pending, type View } from './conversation'
import { planEnds } from './Plan'
import { downloadText } from './download'
import { copyLater } from './icons'
import { hideSecrets } from './Secret'
import { deeds } from './Steps'
import { locale, say } from './text'
import { toast } from './Toast'

/** Reads all of a conversation, the part no screen has loaded too. */
async function readAll(id: string) {
  const all: Item[] = []
  for (;;) {
    const {items} = await request<View>(conversationEndpoint(id) + '?refresh=1&limit=200' + (all.length ? '&before=' + all[0].id : ''))
    all.unshift(...items)
    if (items.length < 200) return all
  }
}

const aside = (text: string) => '> ' + text.trim().replace(/\s*\n\s*/g, '\n> ')

/** What was said as Markdown, with a line for what the assistant did in between. What the screen hides stays hidden, for such a file is often made for others. */
async function markdown(id: string, title: string) {
  const parts = ['# ' + title], asked = new Map<string, Pending>()
  let speaker = ''
  const heading = (who: string, at: string) => parts.push(`## ${who} · ${new Date(at).toLocaleString(locale, {dateStyle: 'medium', timeStyle: 'short'})}`)
  for (const it of await readAll(id)) {
    const data = it.data
    if (it.kind === 'human') {
      heading(say('사람'), it.recorded_at)
      if (it.text) parts.push(it.text)
      if (it.images?.length) parts.push(aside(say('이미지 {n}개', {n: it.images.length})))
      if (it.files?.length) parts.push(aside(it.files.map(f => f.name).join(', ')))
    } else if (it.kind === 'assistant') {
      // What it writes between the calls of one turn is one answer.
      if (speaker !== it.kind) heading(say('도우미'), it.recorded_at)
      parts.push(it.text ?? '')
    } else if (it.kind === 'tools') parts.push(aside(deeds(it.calls ?? [])))
    else if (it.kind === 'notice') parts.push(aside(it.text ?? ''))
    else if (data && 'tool' in data) asked.set(data.id, data)
    else if (data?.answers) parts.push(...Object.entries(data.answers).map(([question, answers]) => aside(question + '\n' + answers.map(a => '✓ ' + a).join('\n'))))
    else if (it.kind === 'plan' && data) parts.push(aside([say('계획'), asked.get(data.id)?.name, planEnds[data.decision]].filter(Boolean).join(' · ')))
    else if (it.kind === 'permission' && data) parts.push(aside(`${decisions[data.decision]} \`${asked.get(data.id)?.target ?? it.text}\``))
    if (it.kind === 'human' || it.kind === 'assistant') speaker = it.kind
  }
  return hideSecrets(parts.filter(part => part && part !== '> ').join('\n\n')) + '\n'
}

export const saveChat = async (id: string, title: string) => downloadText(title + '.md', await markdown(id, title), 'text/markdown')

export async function copyChat(id: string, title: string) {
  await copyLater(markdown(id, title))
  toast(say('복사했습니다'))
}
