import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { conversationEndpoint, request } from './api'
import type { View } from './conversation'
import { streamParts, watchChat, type StreamPart } from './events'
import { withoutNext } from './NextWords'
import { useRead } from './useRead'

/** Reads a conversation and what goes on in it while it is on the screen. Its reader is made anew for another one. */
export function useChat(id: string) {
  const [version, setVersion] = useState(0)
  const [agentsVersion, setAgentsVersion] = useState(0)
  const [terminalsVersion, setTerminalsVersion] = useState(0), [pagesVersion, setPagesVersion] = useState(0)
  const [reviewVersion, setReviewVersion] = useState(0)
  const [commandOutput, setCommandOutput] = useState('')
  const [live, setLive] = useState<StreamPart[]>()
  const revision = useRef(0), outputRevision = useRef(0)
  // The words are read whole when the page came in the middle of them.
  const recoverStream = useRef(true)
  const recoveryTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const refresh = () => setVersion(v => v + 1)
  const read = useCallback(async (path: string, body?: unknown, signal?: AbortSignal) => {
    const stamp = revision.current, outputStamp = outputRevision.current
    const data = await request<View>(path, body, signal)
    if (signal?.aborted) return data
    if (outputStamp === outputRevision.current) setCommandOutput(data.command?.last ?? '')
    if (stamp === revision.current) { setLive(data.stream); recoverStream.current = false }
    // The words went on meanwhile. What had ended before the question is in the answer.
    else setLive(parts => parts?.filter(p => p.ended === undefined || p.ended > stamp))
    return data
  }, [])
  const chat = useRead<View>(id ? conversationEndpoint(id) : '', version, read, true)
  const view = chat?.error ? undefined : chat?.data
  const tasks = useRef<string[]>([])
  useEffect(() => { tasks.current = view?.tasks.map(t => t.id) || [] }, [view])
  useEffect(() => {
    if (!id) return
    const terminals = () => setTerminalsVersion(v => v + 1), pages = () => setPagesVersion(v => v + 1), review = (run: boolean) => { if (run) refresh(); setReviewVersion(v => v + 1) }
    const agents = () => setAgentsVersion(v => v + 1)
    const leave = watchChat(id, {
      reread: refresh,
      commandOutput: line => { outputRevision.current++; setCommandOutput(line) },
      stream: delta => {
        revision.current++
        if (recoverStream.current) {
          clearTimeout(recoveryTimer.current)
          recoveryTimer.current = setTimeout(refresh, 120)
        }
        const now = revision.current
        setLive((parts = []) => delta ? streamParts(parts, delta) : parts.map(p => ({ended: now, ...p})))
      },
      agents: (changed, background) => { if (background) refresh(); if (background || tasks.current.some(task => changed.has(task))) agents() },
      terminals, pages, review,
      back: () => { agents(); terminals(); pages(); review(true) },
      broken: () => { recoverStream.current = true },
    })
    return () => { clearTimeout(recoveryTimer.current); leave() }
  }, [id])
  const parts = live ?? view?.stream, shown = useMemo(() => parts?.map(p => ({...p, text: withoutNext(p.text)})) ?? [], [parts])
  return {view, error: chat?.error, live: shown, commandOutput, refresh, version, agentsVersion, terminalsVersion, pagesVersion, reviewVersion}
}
