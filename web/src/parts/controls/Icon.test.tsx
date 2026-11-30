import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { Icon, iconNames } from './Icon';
import type { IconName } from './Icon';

// The legacy console's complete public icon vocabulary, independent of the new registry.
const legacyNames: readonly IconName[] = [
  'play', 'square', 'pause', 'playall', 'retry', 'minimize', 'maximize', 'restore', 'close',
  'plus', 'refresh', 'send', 'arrowUp', 'clip', 'copy', 'pencil', 'trash', 'x', 'code', 'zap',
  'link', 'key', 'eye', 'eyeOff', 'power', 'filter', 'checkcheck', 'reply', 'forward',
  'expand', 'collapse', 'panel', 'down', 'newchat', 'bell', 'alert', 'triangle', 'check',
  'list', 'rank', 'layers', 'users', 'cpu', 'graph', 'more', 'grip', 'folder', 'board',
  'chat', 'chart', 'compare', 'settings', 'search', 'spinner', 'globe', 'moon',
  'menu', 'textSize',
];
it.each(legacyNames)('renders the %s glyph with an accessible name when meaningful', name => {
  render(<Icon name={name} label={name} />);
  const icon = screen.getByRole('img', { name });
  expect(icon.querySelector('path, rect, circle, line, polyline, polygon, ellipse')).not.toBeNull();
});
it('exports the complete vocabulary and hides decorative glyphs from assistive technology', () => {
  expect([...iconNames].sort()).toEqual([...legacyNames].sort());
  render(<button><Icon name="plus" />추가</button>);
  expect(screen.getByRole('button', { name: '추가' })).toBeTruthy();
  expect(screen.queryByRole('img')).toBeNull();
});
