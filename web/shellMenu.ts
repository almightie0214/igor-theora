import { conversationEndpoint, request } from './api'
import type { Shells } from './open'
import type { Line } from './PointMenu'
import { toastFailure } from './Toast'

/** The commands with which the project prepares and checks its work, each to be put in a shell. */
export const commandLines = (conversation: string, {put}: Shells): Promise<Line[]> =>
  request<{commands: string[]}>(conversationEndpoint(conversation) + '/commands')
    .then(({commands}) => commands.map(name => ({name, icon: 'play' as const, run: () => put(name)})), e => { toastFailure(e); return [] })
