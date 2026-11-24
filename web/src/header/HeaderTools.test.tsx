import { Activity, useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Button } from '../parts/controls';
import { HeaderTools, HeaderToolsProvider, HeaderToolSlot } from './HeaderTools';

function ScreenTools() {
  const [count, setCount] = useState(0);
  return <HeaderTools create={<Button onPress={() => setCount(count + 1)}>Create fixture</Button>}><Button>Count {count}</Button></HeaderTools>;
}
function Example() {
  const [visible, setVisible] = useState(true);
  return <HeaderToolsProvider><header><HeaderToolSlot name="create" /><HeaderToolSlot name="tools" /></header>
    <Button onPress={() => setVisible(!visible)}>Toggle fixture</Button><Activity mode={visible ? 'visible' : 'hidden'}><ScreenTools /></Activity>
  </HeaderToolsProvider>;
}
it('hosts screen-owned tools, collapses empty slots and retains local state while inactive screens hide their portals', async () => {
  const user = userEvent.setup(); render(<Example />); const create = screen.getByRole('button', { name: 'Create fixture' });
  const header = create.closest('header')!;
  const createSlot = header.querySelector('.header-create')!, toolsSlot = header.querySelector('.header-tools')!;
  expect(createSlot.hasAttribute('data-empty')).toBe(false); expect(toolsSlot.hasAttribute('data-empty')).toBe(false);
  await user.click(create); expect(screen.getByRole('button', { name: 'Count 1' })).toBeTruthy(); expect(create.closest('header')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: 'Toggle fixture' })); expect(screen.queryByRole('button', { name: 'Create fixture' })).toBeNull();
  expect(createSlot.hasAttribute('data-empty')).toBe(true); expect(toolsSlot.hasAttribute('data-empty')).toBe(true);
  await user.click(screen.getByRole('button', { name: 'Toggle fixture' })); expect(screen.getByRole('button', { name: 'Count 1' })).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Create fixture' })).toBe(create);
  expect(createSlot.hasAttribute('data-empty')).toBe(false); expect(toolsSlot.hasAttribute('data-empty')).toBe(false);
});
