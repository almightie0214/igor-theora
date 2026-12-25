import { useRef } from 'react'
import { conversationEndpoint } from './api'
import type { View } from './conversation'
import { useRead } from './useRead'

/** GET /api/conversations/{id}/overview: what the conversation made, the pages of the web it read and the addresses of this computer that
 * its shells and commands printed, the newest first. */
export interface Made { kind: 'file' | 'visual' | 'canvas'; name: string; id?: number }
interface Overview { made: Made[]; pages: string[]; servers: string[] }

/** Reads it once, and again when a turn has ended. */
export function useMade(view: View) {
  const working = ['working', 'preparing', 'asking', 'rewinding'].includes(view.status), was = useRef(working), ended = useRef(0)
  if (was.current && !working) ended.current++
  was.current = working
  return useRead<Overview>(conversationEndpoint(view.id) + '/overview', ended.current)
}
