import { createContext, useMemo, useRef } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { inApp, send } from './Desktop'
import { base, getFile } from './files'
import { copyLater } from './icons'
import { copyLink, readLink } from './address'
import { isLocal } from './pages'
import { openMenu, type Line } from './PointMenu'
import { say } from './text'
import { copyAndSay, toast, toastFailure } from './Toast'

/** What a link points at: a conversation or a Task, a page of the web, a file or a folder. */
export type Target = {kind: 'console'; address: string} | {kind: 'web'; address: string} | {kind: 'file'; path: string; line?: number; to?: number} | {kind: 'folder'; path: string}

// A path with a folder (web/Panel.tsx, C:\x\y.go, /tmp/a.txt), or a bare file name followed by its line (main.go:12), and the lines meant.
// A name may be in any language, its ending is not: the Korean word that follows a path is not a part of it.
const letter = String.raw`\p{L}\p{M}\p{N}_`, name = `[${letter}.-]`
const path = String.raw`((?:[A-Za-z]:[\\/]|/)?(?:${name}+[\\/])+${name}*[${letter}]\.[A-Za-z0-9]+|${name}*[${letter}]\.[A-Za-z0-9]+(?=:\d))(?::(\d+)(?:-(\d+))?)?`
const wholePath = new RegExp('^' + path + '$', 'u')
// A folder ends with a slash. In the middle of words one name with a slash is too often no folder.
const folder = (least: number) => String.raw`((?:[A-Za-z]:[\\/]|/)?(?:${name}*[${letter}][\\/]){${least},})`, wholeFolder = new RegExp('^' + folder(1) + '$', 'u')
/** What words hold that can be pressed: an address up to the Korean word that follows it, or a path. */
export const links = new RegExp(String.raw`(?:https?|theora)://[^\s"'<>(){}|\\^\x60\p{Script=Hangul}]*[\w/#=&%+-]|(?<![${letter}./\\:-])(?:` + path + String.raw`(?![\w/\\])|` + folder(2) + String.raw`(?![${letter}./\\]))`, 'gu')

/** Reads what a link points at. Nothing else is one: another program's address, or one with a name before its host, stays words. */
export function targetOf(text: string): Target | undefined {
  const own = (/^theora:/i.test(text) || text.startsWith(location.origin + '/')) && readLink(text)
  if (own && own.path) return {kind: 'console', address: own.path}
  if (/^https?:/i.test(text)) return URL.canParse(text) && !new URL(text).username && !new URL(text).password ? {kind: 'web', address: text} : undefined
  const file = wholePath.exec(text)
  if (file) return {kind: 'file', path: file[1], line: Number(file[2]) || undefined, to: Number(file[3]) || undefined}
  return wholeFolder.test(text) ? {kind: 'folder', path: text} : undefined
}

/** The programs of this computer, on a screen that is on it: the editors it has, the one for text, and the endings of the files that open in their own program. */
export interface Here { editors: Editor[]; editor?: Editor; programs: string[]; choose: (id: string) => Promise<void> }
export interface Editor { id: string; name: string }
/** The conversation the paths on a part of the screen are of, and how one opens in its panel. */
export interface Files { conversation: string; /** The folder that it works in. */ repo?: string; here?: Here; /** The folder of the text that names them, if it is itself a file. */ folder?: string; open: (path: string, line?: number, to?: number) => void; openFolder: (path: string) => void; /** Shows an address in the browser of the panel. */ page: (address: string) => void; /** Brings a page forward that is open there, unless the panel is shut. */ turnTo: (page: string) => void; shells: Shells }
/** What can be done with the shells of the conversation: a new one of a kind opens, a command is put in one, one gets a name, or a new one takes the place of one that ended. */
export interface Shells { open: (kind: string) => void; put: (command: string) => void; rename: (item: string) => void; restart: (item: string) => void }
/** Where links lead from a part of the screen, and into which message box what it says for the person goes: write puts words
 * after the ones there, or into the empty box of a new conversation in a project. The person sends them. Without files a path
 * there is only words. */
interface Lead { go: (address: string, apart: boolean) => void; write: (words: string, project?: string) => void; files?: Files }
export const Leads = createContext<Lead>({go() {}, write() {}})
/** Gives the links of a part of the screen the latest of these without drawing them again. */
export function useLeads(now: Lead): Lead {
  const latest = useRef(now), {conversation, repo, here} = now.files ?? {}
  latest.current = now
  return useMemo(() => ({go: (...to) => latest.current.go(...to), write: (...words) => latest.current.write(...words),
    files: conversation === undefined ? undefined : {conversation, repo, here, open: (...to) => latest.current.files?.open(...to), openFolder: path => latest.current.files?.openFolder(path), page: address => latest.current.files?.page(address), turnTo: page => latest.current.files?.turnTo(page),
      shells: {open: kind => latest.current.files?.shells.open(kind), put: command => latest.current.files?.shells.put(command), rename: item => latest.current.files?.shells.rename(item), restart: item => latest.current.files?.shells.restart(item)}}}), [conversation, repo, here])
}

/** Opens a page in the person's own browser. */
export function openOutside(address: string) {
  if (inApp()) send('open ' + address)
  // Without noopener the new window would start with a copy of the tabs of this one.
  else window.open(address, '_blank', 'noopener')
}
/** The same for a page whose address is still being asked for: a browser opens one only while the press counts as the person's. */
export function openLater() {
  if (inApp()) return (address?: string) => { if (address) send('open ' + address) }
  const tab = window.open('about:blank', '_blank')
  return (address?: string) => {
    if (!address) tab?.close()
    else if (tab) { tab.opener = null; tab.location.href = address }
    else location.href = address // A blocked one leaves this tab.
  }
}

export const nameOf = (to: Target) => to.kind === 'folder' ? to.path : to.kind === 'file' ? to.path + (to.line ? ':' + to.line + (to.to ? '-' + to.to : '') : '') : to.address

/** The one place that opens what a link points at. `out` is the other way of the two: a press with Ctrl or the middle button. */
export function open(to: Target, {go, files}: Lead, out = false) {
  if (to.kind === 'web') {
    if (staysHere(to, files) && !out) files!.page(to.address)
    else openOutside(to.address)
  } else if (to.kind === 'console') go(to.address, out)
  else if (out && files?.here) void openHere(files.conversation, to.path, to.kind === 'folder' ? 'folder' : files.here, to.kind === 'file' ? to.line : 0)
  else if (to.kind === 'folder') files?.openFolder(to.path)
  else files?.open(to.path, to.line, to.to)
}
/** Whether a page opens in the panel: in the app any does, and elsewhere one of this computer, which another device cannot even reach. */
export const staysHere = (to: Target, files?: Files) => to.kind === 'web' && !!files && (inApp() || isLocal(to.address))
/** Whether a press asks for the other way. */
export const asksOut = (e: {ctrlKey: boolean; metaKey: boolean; button: number}) => e.ctrlKey || e.metaKey || e.button === 1

/** What the menu of a link offers. */
export function linesFor(to: Target, leads: Lead, /** What opens the page here, if something does. */ within?: Line): Line[][] {
  const {files} = leads
  if (to.kind === 'web') return [[...within ? [within] : files ? [{name: say('패널에서 열기'), icon: 'panel', run: () => files.page(to.address)} satisfies Line] : [], {name: inApp() ? say('바깥에서 열기') : say('새 브라우저 탭으로 열기'), icon: 'ext', run: () => openOutside(to.address)},
    {name: say('주소 복사'), icon: 'copy', run: () => copyAndSay(to.address, undefined, say('주소를 복사했습니다') + ' · ' + to.address)}]]
  if (to.kind === 'console') return [[{name: say('열기'), icon: 'comment', run: () => leads.go(to.address, false)}, {name: say('새 탭으로 열기'), icon: 'plus', run: () => leads.go(to.address, true)},
    {name: say('주소 복사'), icon: 'copy', run: () => copyLink(to.address)}]]
  if (files && to.kind === 'folder') return [[{name: say('폴더 나무에서 보기'), icon: 'folders', run: () => open(to, leads)}, ...linesForFolder(files, to.path)]]
  return files && to.kind === 'file' ? [[{name: say('패널에서 열기'), icon: 'panel', run: () => open(to, leads)}, ...linesForFile(files.conversation, to.path, files.here, to.line)]] : []
}
/** What can be done with a file wherever its name stands. */
export function linesForFile(conversation: string, path: string, here?: Here, line = 0): Line[] {
  const run = (as: Here | 'folder') => () => openHere(conversation, path, as, line), own = here && isProgramFile(here, path)
  const outside: Line[] = here ? [own ? {name: say('기본 프로그램으로 열기'), icon: 'ext', run: run(here)} : {name: say('편집기로 열기'), icon: 'ext', side: here.editor?.name, run: run(here)},
    ...!own && here.editors.length > 1 ? [{name: say('편집기 고르기…'), run: at => openMenu(say('편집기'), at, [here.editors.map(e => ({name: e.name, chosen: e === here.editor, run: async () => { await here.choose(e.id); await run(here)() }}))])} satisfies Line] : [],
    {name: say('탐색기에서 보기'), icon: 'folder', run: run('folder')}] : []
  return [...outside,
  {name: say('경로 복사'), icon: 'copy', run: () => copyPath(conversationEndpoint(conversation), path)},
  {name: say('받기'), icon: 'dl', run: () => getFile(conversation, path)}]
}
export const linesForFolder = ({conversation, here}: Files, path: string): Line[] => [
  ...here ? [{name: say('탐색기에서 열기'), icon: 'folder', run: () => openHere(conversation, path, 'folder')} satisfies Line] : [],
  {name: say('경로 복사'), icon: 'copy', run: () => copyPath(conversationEndpoint(conversation), path)}]

const isProgramFile = ({programs}: Here, path: string) => programs.includes(/\.(\w+)$/.exec(path)?.[1].toLowerCase() ?? '')
/** Opens a file in a program of this computer, text in the editor and another in its own, or shows it in the file manager.
 * The server decides what may be opened. */
export const openHere = (conversation: string, path: string, by: Here | 'folder', line = 0) => {
  const as = by === 'folder' ? by : isProgramFile(by, path) ? 'program' : 'editor'
  return request<{as: string}>(conversationEndpoint(conversation) + '/reveal', {path, as, line}).then(done => {
    if (done.as !== as) toast(say('편집기로 열 수 없는 파일이라 탐색기에서 고르기만 합니다') + ' · ' + base(path))
  }, e => toastFailure(new Error(say('열 수 없음 · {error}', {error: errorText(e)}))))
}
/** Shows what changed in a file since the last commit in the program that the person's Git compares with. */
export const compareOutside = (conversation: string, path: string) =>
  request(conversationEndpoint(conversation) + '/reveal', {path, as: 'compare'}).catch(e => toastFailure(new Error(say('열 수 없음 · {error}', {error: errorText(e)}))))
/** Copies the path of a file on the computer that has it. */
export const copyPath = (endpoint: string, path: string) =>
  copyLater(request<{path: string}>(endpoint + '/file-path?' + new URLSearchParams({path})).then(file => file.path))
    .then(() => toast(say('경로를 복사했습니다') + ' · ' + path), e => toastFailure(new Error(say('클립보드에 복사할 수 없음 · {error}', {error: errorText(e)}))))
