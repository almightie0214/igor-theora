import { useLayoutEffect, useRef, type ComponentProps, type RefObject } from 'react'

/** Keep edits in the browser's value, not in the textarea's child text (defaultValue).
 * Replacing that node on every keystroke invalidates ancestor :has rules across the chat.
 * Only changes from outside the field, such as a restored draft, need a write. */
export function DraftArea({value, ref, ...props}: Omit<ComponentProps<'textarea'>, 'value' | 'defaultValue' | 'children' | 'ref'> & {
  value: string; ref?: RefObject<HTMLTextAreaElement | null>
}) {
  const own = useRef<HTMLTextAreaElement>(null), field = ref ?? own
  useLayoutEffect(() => {
    const box = field.current!
    if (box.value !== value) box.value = value
  }, [field, value])
  return <textarea {...props} ref={field}/>
}
