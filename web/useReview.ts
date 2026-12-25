import { conversationEndpoint, request } from './api'
import type { View } from './conversation'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useKept } from './useKept'
import { useRead } from './useRead'

/** line is after the change, 0 for all of the file; quote is the line as the model saw it, without the space around it. */
export interface Finding { path: string; line: number; level: 'important' | 'existing' | 'minor'; text: string; quote?: string; state?: 'fix' | 'skip' }
/** What a model made of a comparison. The sum of a file names the change it saw, and at names the review. */
export interface Review {
  at: string; range: string; provider: string; model: string; summary: string; order: string[]
  files: Record<string, {sum: string; about?: string; mechanical?: boolean}>; findings: Finding[]
}
/** One under way, or one that failed. */
export interface Reviewing { at: string; range: string; provider: string; model: string; retry?: View['retry']; failed?: string }
/** GET /api/conversations/{id}/review. seen has the sum of each change that the person has seen, by its path. */
interface ReviewState { seen?: Record<string, string>; review?: Review; run?: Reviewing }
export interface Reviewed extends ReviewState { /** Closes one that ended. */ close: (at: string) => void }

export const levelNames: Record<Finding['level'], [name: string, look: string]> = {
  important: [say('중요'), 'err'], existing: [say('전부터 있던 문제'), 'warn'], minor: [say('사소함'), 'neu'],
}

/** What a model and the person made of the changes of a conversation. */
export function useReview(conversation: string, version: number): Reviewed {
  const address = conversationEndpoint(conversation) + '/review', state = useRead<ReviewState>(address, version)?.data ?? {}
  // It is gone for good only once the notice that brings it back is.
  const [closed, setClosed] = useKept('closed review ' + conversation, '')
  const drop = (at: string) => void request(address + '?' + new URLSearchParams({at}), undefined, undefined, 'DELETE', true).catch(toastFailure)
  return {...state, review: state.review?.at === closed ? undefined : state.review, close: at => {
    if (state.run?.at === at) return drop(at)
    setClosed(at)
    toast(say('검토를 닫았습니다'), () => setClosed(''), () => drop(at))
  }}
}

export const startReview = (conversation: string, range: string, model: unknown) => request(conversationEndpoint(conversation) + '/review', {range, model})
export const stopReview = (conversation: string) => request(conversationEndpoint(conversation) + '/review/stop', {}).catch(toastFailure)

/** Keeps what the person did with a finding, by its place in the review. */
export const settle = (conversation: string, at: string, n: number, state: 'fix' | 'skip' | '') =>
  request(conversationEndpoint(conversation) + '/review/finding', {at, n, state})
export const markSeen = (conversation: string, path: string, sum: string) =>
  request(conversationEndpoint(conversation) + '/seen', {path, sum}).catch(toastFailure)
