import { useState } from 'react';
import { Button } from 'react-aria-components';
export function Read({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  return <Button className="role-read" aria-expanded={open} onPress={() => setOpen(!open)}><span title={text}>{text || '—'}</span></Button>;
}
