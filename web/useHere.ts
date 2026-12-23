import { useMemo } from 'react'
import type { Here } from './open'
import { usePreferences } from './preferences'

/** What this computer opens files with, on a screen that is on it. */
export function useHere(here = false): Here | undefined {
  const {editors, editor, programs, save} = usePreferences()
  return useMemo(() => here ? {editors, editor: editors.find(e => e.id === editor) ?? editors[0], programs, choose: id => save({editor: id})} : undefined, [here, editors, editor, programs, save])
}
