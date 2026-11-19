import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Shell } from './Shell';
import { editableField } from './environment';

it.each([
  ['input', {}, true], ['input', { type: 'number' }, true], ['input', { type: 'checkbox' }, false],
  ['input', { type: 'file' }, false], ['input', { readonly: '' }, false],
  ['input', { disabled: '' }, false], ['textarea', {}, true],
  ['div', { contenteditable: 'true' }, true], ['div', { contenteditable: 'false' }, false],
  ['button', {}, false],
] as const)('recognizes editable %s %o without folding for other controls', (tag, attributes, expected) => {
  const node = document.createElement(tag);
  Object.entries(attributes).forEach(([key, value]) => node.setAttribute(key, value));
  document.body.append(node);
  try { expect(editableField(node)).toBe(expected); } finally { node.remove(); }
});

it('keeps the input identity, selection and address through keyboard viewport changes and zoom fallback', async () => {
  const original = Object.getOwnPropertyDescriptor(window, 'visualViewport');
  const viewport = Object.assign(new EventTarget(), { width: 390, height: 470, offsetTop: 100, offsetLeft: 0, scale: 1 });
  Object.defineProperty(window, 'visualViewport', { configurable: true, value: viewport });
  try {
    const mounted = render(<Shell><label>Message<textarea /></label></Shell>);
    const user = userEvent.setup();
    const input = screen.getByRole('textbox') as HTMLTextAreaElement;
    await user.type(input, 'unsent message');
    input.setSelectionRange(2, 5, 'backward');
    const href = location.href;
    await act(async () => {
      viewport.height = 350; viewport.offsetTop = 120;
      viewport.dispatchEvent(new Event('resize')); viewport.dispatchEvent(new Event('scroll'));
      viewport.scale = 2; viewport.dispatchEvent(new Event('resize'));
      viewport.scale = 1; viewport.height = Number.NaN; viewport.dispatchEvent(new Event('resize'));
    });
    expect(screen.getByRole('textbox')).toBe(input);
    expect(input.value).toBe('unsent message'); expect(document.activeElement).toBe(input);
    expect(input.selectionStart).toBe(2); expect(input.selectionEnd).toBe(5); expect(input.selectionDirection).toBe('backward');
    expect(location.href).toBe(href);
    mounted.unmount();
  } finally {
    if (original) Object.defineProperty(window, 'visualViewport', original);
    else Reflect.deleteProperty(window, 'visualViewport');
  }
});
