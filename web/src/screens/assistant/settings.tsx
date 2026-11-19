import type { SettingsSection } from '../settings/contract';
import { ProfileSettings } from './ProfileSettings';
import { MCPSettings } from './MCPSettings';
export default [
  { id: 'assistant', tab: 'chat', order: 10, Component: ProfileSettings },
  { id: 'mcp', tab: 'mcp', order: 10, needsServerSettings: false, Component: MCPSettings },
] satisfies readonly SettingsSection[];
