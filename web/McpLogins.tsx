import { useEffect, useRef } from 'react'
import { errorText, request } from './api'
import { Icon } from './icons'
import { openLater } from './open'
import { say } from './text'
import { toast, toastFailure } from './Toast'

/** Opens the page to log in to a server with. */
export async function logIn(name: string) {
  const go = openLater()
  try { go((await request<{url?: string}>('/api/mcp/' + encodeURIComponent(name) + '/login', {})).url) }
  catch (e) { go(); throw e }
}

/** A server that a conversation cannot call before the person logs in, or puts in a token where the server takes no login of Theora's. */
export interface McpLogin { name: string; token?: boolean }
/** Opens the settings where the token of a server goes. */
export const tokenPath = (name: string) => '/settings/tools#token-' + encodeURIComponent(name)
/** Opens the settings with what it takes to add the server of a GitHub, such as github.com. */
export const gitHubPath = (host: string) => '/settings/tools#github-' + encodeURIComponent(host)

const none: McpLogin[] = []
export function McpLogins({servers = none, go}: {servers?: McpLogin[]; go: (path: string) => void}) {
  const asked = useRef(new Set<string>())
  useEffect(() => {
    for (const name of asked.current) if (!servers.some(s => s.name === name)) {
      asked.current.delete(name)
      toast(say('다음 말부터 {name}에 연결됩니다', {name}))
    }
  }, [servers])
  return servers.map(({name, token}) => <div className="flow" key={name}><Icon name="alert"/><span>{token ? say('{name}에 토큰을 넣어야 합니다', {name}) : say('{name}에 로그인해야 합니다', {name})}</span>
    <button type="button" className="btn" onClick={() => { asked.current.add(name); if (token) go(tokenPath(name)); else logIn(name).catch(toastFailure) }}>{token ? say('토큰 넣기') : say('로그인')}</button></div>)
}
