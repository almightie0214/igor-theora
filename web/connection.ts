import { createContext, useContext } from 'react'
import type { AccountProvider } from './api'
import { say } from './text'

export interface Connection { transport?: 'cli'|'direct'; /** A subscription pays for it, and not a key by the token. */ subscription?: boolean }

/** How a model is reached: what pays for it, and whether Theora asks the service itself or a CLI does. What pays for an agent
 * that the person wrote down is not known. */
export const connectionOf = ({transport, subscription}: Connection) =>
  transport === 'cli' ? subscription ? say('구독 · 공식 프로그램') : say('다른 프로그램') : subscription ? say('구독 · 직접 연결') : say('API · 직접 연결')

const all: Connection[] = [{subscription: true}, {subscription: true, transport: 'cli'}, {}, {transport: 'cli'}]
/** The same of several, each way once and always in one order. */
export function connections(of: Connection[]) {
  const names = new Set(of.map(connectionOf))
  return all.map(connectionOf).filter(name => names.has(name))
}

/** The providers there are, for what shows that one of them answered. */
export const Providers = createContext<AccountProvider[]>([])
/** Tells by the id of a provider how it is reached. Of one that is gone it tells nothing. */
export function useConnection() {
  const providers = useContext(Providers)
  return (id?: string) => {
    const p = providers.find(p => p.id === id)
    return p ? connectionOf(p) : ''
  }
}
