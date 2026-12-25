import { useEffect } from 'react'
import { errorText, request } from './api'
import type { Attentions } from './attention'

/** What waits only to be looked at is seen once it is on the screen. */
export function useSeen(shown: (string | false | undefined)[], attention: Attentions, fail: (error: string) => void) {
  const ids = shown.filter(id => id && attention[id]?.state === 'wait' && !attention[id].ask).join()
  useEffect(() => {
    if (ids) request('/api/seen', {ids: ids.split(',')}).then(() => fail(''), err => fail(errorText(err)))
  }, [ids])
}
