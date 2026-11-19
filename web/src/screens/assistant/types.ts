export type AssistantRule = { kind: 'run' | 'send'; target: string[]; outside: boolean; action: 'allow' | 'ask' | 'deny' };
export type AssistantProfile = { name: string; avatar: string; mode: 'sandbox' | 'unrestricted'; folders: string[]; detect_threshold: number; rules: AssistantRule[] };
export type AssistantRequest = {
  seq: number; kind: 'run' | 'send' | 'write'; tool?: string; argv?: string[]; cwd?: string; outside?: boolean;
  path?: string; bytes?: number; exists?: boolean; old?: string; new?: string; preview?: string; input?: string; reason?: string;
};
export type AssistantAsk = { run: number; request: AssistantRequest; status: string };
export type AssistantTurn = { id: number; asks?: readonly AssistantAsk[]; blocked?: readonly { source: string; text: string }[]; undo?: readonly string[]; undo_result?: string };
export type MCPServer = { name: string; kind: string; command?: string[]; url?: string; tools?: string[]; state: string; error?: string; token_configured?: boolean; env_configured?: boolean; tool_count?: number };
export const emptyProfile: AssistantProfile = { name: '', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.65, rules: [] };
