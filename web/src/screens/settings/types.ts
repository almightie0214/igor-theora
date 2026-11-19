import { t } from '../../app/language';

export const settingsMenus = [
  ['accounts', () => t('Provider 계정')], ['roles', () => t('Role·모델')],
  ['execution', () => t('실행 설정')], ['mcp', () => 'MCP'], ['chat', () => t('대화')],
  ['notify', () => t('알림')], ['theme', () => t('테마')], ['gestures', () => t('마우스 제스처')],
] as const;
export type SettingsTab = (typeof settingsMenus)[number][0];
export type Values = Record<string, string | number | boolean | undefined>;
export type SettingsData = {
  revision: string;
  limits?: Values;
  tools?: Values;
  cache?: Values;
  judge?: {
    mode?: string; provider?: string; model?: string; url?: string;
    enabled?: boolean; ready?: boolean; key?: boolean; google_key?: boolean;
    monthly_usd_cap?: number; console_url?: string; google_console_url?: string;
    unused?: readonly string[];
  };
  retrieval?: Values;
  retro?: {
    every?: string; at?: string; configured?: boolean; next?: string | null; running?: boolean;
    last?: { id: number; finished_at: string; status: string; trigger: string; cards: number; failure?: string } | null;
  };
  accounts?: readonly { provider: string; connected?: boolean }[];
  [key: string]: unknown;
};
export type SaveSpec = {
  path: string;
  payload: Record<string, unknown>;
  revision?: boolean;
  apply?: (data: SettingsData, payload: Record<string, unknown>) => SettingsData;
  onAccepted?: (result: Record<string, unknown>) => void;
  onSuccess?: (result: Record<string, unknown>) => void;
  confirm?: () => Promise<boolean>;
};
export type SaveEntry = SaveSpec & {
  base: string;
  phase: 'pending' | 'saving' | 'error' | 'invalid' | 'conflict';
  error: string;
};
export type FormDraft = { value: unknown; base: string; generation: number };
export type SettingsSnapshot = {
  data: SettingsData | null;
  loading: boolean;
  error: string;
  checkedAt?: string;
  conflict: number;
  saves: ReadonlyMap<string, SaveEntry>;
  forms: ReadonlyMap<string, FormDraft>;
};
