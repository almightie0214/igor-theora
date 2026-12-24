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

const none: string[] = []
/** The servers a conversation cannot call before the person logs in. */
export function McpLogins({names = none}: {names?: string[]}) {
  const asked = useRef(new Set<string>())
  useEffect(() => {
    for (const name of asked.current) if (!names.includes(name)) {
      asked.current.delete(name)
      toast(say('다음 말부터 {name}에 연결됩니다', {name}))
    }
  }, [names])
  return names.map(name => <div className="flow" key={name}><Icon name="alert"/><span>{say('{name}에 로그인해야 합니다', {name})}</span>
    <button type="button" className="btn" onClick={() => { asked.current.add(name); logIn(name).catch(toastFailure) }}>{say('로그인')}</button></div>)
}
