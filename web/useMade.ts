import { useRef } from 'react'
import { conversationEndpoint } from './api'
import type { View } from './conversation'
import { useRead } from './useRead'

/** GET /api/conversations/{id}/overview: what the conversation made and the pages of the web it read, the newest first. */
export interface Made { kind: 'file' | 'visual' | 'canvas'; name: string; id?: number }
interface Overview { made: Made[]; pages: string[] }

/** Reads it once, and again when a turn has ended. */
export function useMade(view: View) {
  const working = view.status === 'working' || view.status === 'preparing' || view.status === 'asking', was = useRef(working), ended = useRef(0)
  if (was.current && !working) ended.current++
  was.current = working
  return useRead<Overview>(conversationEndpoint(view.id) + '/overview', ended.current)
}
