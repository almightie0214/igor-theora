import { createContext, useMemo, useRef } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { inApp, send } from './Desktop'
import { getFile } from './files'
import { copyLater } from './icons'
import { copyLink, readLink } from './address'
import type { Line } from './PointMenu'
import { say } from './text'
import { copyAndSay, toast, toastFailure } from './Toast'

/** What a link points at: a conversation or a Task, a page of the web, or a file. */
export type Target = {kind: 'console'; address: string} | {kind: 'web'; address: string} | {kind: 'file'; path: string; line?: number; to?: number}

// A path with a folder (web/Panel.tsx, C:\x\y.go, /tmp/a.txt), or a bare file name followed by its line (main.go:12), and the lines meant.
// A name may be in any language, its ending is not: the Korean word that follows a path is not a part of it.
const letter = String.raw`\p{L}\p{M}\p{N}_`, name = `[${letter}.-]`
const path = String.raw`((?:[A-Za-z]:[\\/]|/)?(?:${name}+[\\/])+${name}*[${letter}]\.[A-Za-z0-9]+|${name}*[${letter}]\.[A-Za-z0-9]+(?=:\d))(?::(\d+)(?:-(\d+))?)?`
const wholePath = new RegExp('^' + path + '$', 'u')
/** What words hold that can be pressed: an address up to the Korean word that follows it, or a path. */
export const links = new RegExp(String.raw`(?:https?|theora)://[^\s"'<>(){}|\\^\x60\p{Script=Hangul}]*[\w/#=&%+-]|(?<![${letter}./\\:-])` + path + String.raw`(?![\w/\\])`, 'gu')

/** Reads what a link points at. Nothing else is one: another program's address, or one with a name before its host, stays words. */
export function targetOf(text: string): Target | undefined {
  const own = (/^theora:/i.test(text) || text.startsWith(location.origin + '/')) && readLink(text)
  if (own && own.path) return {kind: 'console', address: own.path}
  if (/^https?:/i.test(text)) return URL.canParse(text) && !new URL(text).username && !new URL(text).password ? {kind: 'web', address: text} : undefined
  const file = wholePath.exec(text)
  return file ? {kind: 'file', path: file[1], line: Number(file[2]) || undefined, to: Number(file[3]) || undefined} : undefined
}

/** The conversation the paths on a part of the screen are of, and how one opens in its panel. */
export interface Files { conversation: string; /** This screen is on the computer that has them. */ here?: boolean; /** The folder of the text that names them, if it is itself a file. */ folder?: string; open: (path: string, line?: number, to?: number) => void }
/** Where links lead from a part of the screen. Without files a path there is only words. */
interface Lead { go: (address: string, apart: boolean) => void; files?: Files }
export const Leads = createContext<Lead>({go() {}})
/** Gives the links of a part of the screen the latest of these without drawing them again. */
export function useLeads(now: Lead): Lead {
  const latest = useRef(now), {conversation, here} = now.files ?? {}
  latest.current = now
  return useMemo(() => ({go: (...to) => latest.current.go(...to),
    files: conversation === undefined ? undefined : {conversation, here, open: (...to) => latest.current.files?.open(...to)}}), [conversation, here])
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

export const nameOf = (to: Target) => to.kind === 'file' ? to.path + (to.line ? ':' + to.line + (to.to ? '-' + to.to : '') : '') : to.address

/** The one place that opens what a link points at. `out` is the other way of the two: a press with Ctrl or the middle button. */
export function open(to: Target, {go, files}: Lead, out = false) {
  if (to.kind === 'web') openOutside(to.address)
  else if (to.kind === 'console') go(to.address, out)
  else if (out && files?.here) void showInFolder(files.conversation, to.path)
  else files?.open(to.path, to.line, to.to)
}
/** Whether a press asks for the other way. */
export const asksOut = (e: {ctrlKey: boolean; metaKey: boolean; button: number}) => e.ctrlKey || e.metaKey || e.button === 1

/** What the menu of a link offers. */
export function linesFor(to: Target, leads: Lead): Line[][] {
  if (to.kind === 'web') return [[{name: inApp() ? say('바깥에서 열기') : say('새 브라우저 탭으로 열기'), icon: 'ext', run: () => openOutside(to.address)},
    {name: say('주소 복사'), icon: 'copy', run: () => copyAndSay(to.address, undefined, say('주소를 복사했습니다') + ' · ' + to.address)}]]
  if (to.kind === 'console') return [[{name: say('열기'), icon: 'comment', run: () => leads.go(to.address, false)}, {name: say('새 탭으로 열기'), icon: 'plus', run: () => leads.go(to.address, true)},
    {name: say('주소 복사'), icon: 'copy', run: () => copyLink(to.address)}]]
  const {files} = leads
  return files ? [[{name: say('패널에서 열기'), icon: 'panel', run: () => open(to, leads)}, ...linesForFile(files.conversation, to.path, files.here)]] : []
}
/** What can be done with a file wherever its name stands. */
export const linesForFile = (conversation: string, path: string, here?: boolean): Line[] => [
  ...here ? [{name: say('탐색기에서 보기'), icon: 'folder', run: () => showInFolder(conversation, path)} satisfies Line] : [],
  {name: say('경로 복사'), icon: 'copy', run: () => copyPath(conversationEndpoint(conversation), path)},
  {name: say('받기'), icon: 'dl', run: () => getFile(conversation, path)}]

export const showInFolder = (conversation: string, path: string) => request(conversationEndpoint(conversation) + '/reveal', {path})
  .catch(e => toastFailure(new Error(say('탐색기에서 열 수 없음 · {error}', {error: errorText(e)}))))
/** Copies the path of a file on the computer that has it. */
export const copyPath = (endpoint: string, path: string) =>
  copyLater(request<{path: string}>(endpoint + '/file-path?' + new URLSearchParams({path})).then(file => file.path))
    .then(() => toast(say('경로를 복사했습니다') + ' · ' + path), e => toastFailure(new Error(say('클립보드에 복사할 수 없음 · {error}', {error: errorText(e)}))))
