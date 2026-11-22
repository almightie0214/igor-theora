import { useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Checkbox } from './Checkbox';

it('toggles selection via click and Space key and honours disabled state', async () => {
  const user = userEvent.setup();
  const seen: boolean[] = [];
  function Harness() {
    const [checked, setChecked] = useState(false);
    return <>
      <Checkbox isSelected={checked} onChange={next => { seen.push(next); setChecked(next); }}>항목 선택</Checkbox>
      <Checkbox aria-label="잠긴 항목" isSelected isDisabled onChange={next => seen.push(next)} />
    </>;
  }
  render(<Harness />);
  const box = screen.getByRole('checkbox', { name: '항목 선택' }) as HTMLInputElement;
  const disabled = screen.getByRole('checkbox', { name: '잠긴 항목' }) as HTMLInputElement;
  expect(box.checked).toBe(false);
  expect(disabled.checked).toBe(true);
  expect(disabled.disabled).toBe(true);
  await user.click(box);
  expect(box.checked).toBe(true);
  await user.keyboard(' ');
  expect(box.checked).toBe(false);
  await user.click(disabled);
  expect(seen).toEqual([true, false]);
});
