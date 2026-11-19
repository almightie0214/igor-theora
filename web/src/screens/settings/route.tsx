import type { Route } from '../../app/route';
import { SettingsScreen } from './SettingsScreen';
export default {
  name: 'settings', paths: ['/settings', /^\/settings\/(accounts|roles|execution|mcp|chat|notify|theme|gestures)$/], Screen: SettingsScreen,
} satisfies Route;
