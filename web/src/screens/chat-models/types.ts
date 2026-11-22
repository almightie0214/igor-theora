// Wire fields consumed from /api/settings and the console provider list.
export type ProviderID = 'codex' | 'claude' | 'xai' | 'coral' | 'hive' | 'tokenharbor' | 'vertex' | 'agy' | 'claudecode';
export type ModelChoice = {
  readonly provider: ProviderID;
  readonly model: string;
  readonly effort?: string;
  readonly service_tier?: string;
  readonly context_tokens?: number;
};
export type ServiceTier = { readonly id: string; readonly name?: string };
export type ModelCapability = {
  readonly context_tokens?: number;
  // null/absent is unconfirmed; [] is confirmed unsupported.
  readonly reasoning_efforts?: readonly string[] | null;
  readonly service_tiers?: readonly ServiceTier[] | null;
};
export type ModelItem = ModelCapability & {
  readonly id: string;
  readonly capability_lookup_failed?: boolean;
};
export type ModelCatalog = Readonly<Partial<Record<ProviderID, readonly ModelItem[]>>> & {
  readonly status?: Readonly<Partial<Record<ProviderID, { readonly ok: boolean; readonly error?: string }>>>;
};
export type ModelSettings = {
  readonly roles: Readonly<Record<string, readonly ModelChoice[]>>;
  readonly models: ModelCatalog;
  readonly design_model?: ModelChoice | null;
};
export type ModelProvider = { readonly id: ProviderID; readonly name: string; readonly connected: boolean };
export type ChatContext = {
  readonly context_model: string;
  readonly context_used: number;
  readonly context_window: number;
  readonly context_turn: number;
};
