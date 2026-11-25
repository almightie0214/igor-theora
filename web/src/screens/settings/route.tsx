import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';

export default {
  name: 'settings', paths: ['/settings', /^\/settings\/(accounts|roles|execution|mcp|chat|notify|theme|gestures)$/],
  ...lazyScreen(() => import('./SettingsScreen').then(m => m.SettingsScreen)),
} satisfies Route;
