import type { APIRequestContext } from '@playwright/test';
import { expect } from './test';

type Model = { id: string; context_tokens?: number; reasoning_efforts?: string[]; service_tiers?: unknown[] };
type Settings = { revision: string; models_shown: string[] | null; models: Record<string, Model[]> };
export type Turn = { id: number; text: string; delivery: string; edit_version: number; request_id: string;
  attachments: { id: number; name: string; mime: string; size: number }[] };
export type Detail = { chat: { id: number; project: string }; turns: Turn[] };

export async function readDetail(request: APIRequestContext, chat: number): Promise<Detail> {
  const response = await request.get(`/api/design/${chat}`);
  expect(response.status()).toBe(200);
  return response.json() as Promise<Detail>;
}

export async function fixturePost(request: APIRequestContext, origin: string, path: string, data: unknown) {
  const response = await request.post(path, { data, headers: { origin } });
  expect(response.status(), `${path}: ${await response.text()}`).toBe(200);
  return response.json() as Promise<Record<string, unknown>>;
}

// Only used with settingsTest's mutex and its private uicheck --serve HOME.
export async function prepareChatModel(request: APIRequestContext, origin: string) {
  if (!process.env.THEORA_E2E_FIXTURE_PORT || !process.env.THEORA_E2E_PREVIEW_PORT) throw new Error('Missing private fixture ports');
  const saved = await (await request.get('/api/settings')).json() as Settings;
  const capabilities = Object.fromEntries(Object.entries(saved.models).flatMap(([provider, models]) => models.map(model => [
    `${provider}:${model.id}`, { context_tokens: model.context_tokens ?? 0, reasoning_efforts: model.reasoning_efforts, service_tiers: model.service_tiers },
  ])));
  const model = { provider: 'codex', model: 'parity-isolated', effort: 'high', context_tokens: 64000 };
  const key = `${model.provider}:${model.model}`;
  await fixturePost(request, origin, '/settings/models', { revision: saved.revision,
    shown: [...(saved.models_shown ?? []), key], capabilities: { ...capabilities, [key]: { context_tokens: 64000, reasoning_efforts: ['high'] } } });
  return { model, restore: async () => {
    const current = await (await request.get('/api/settings')).json() as Settings;
    await fixturePost(request, origin, '/settings/models', { revision: current.revision, shown: saved.models_shown ?? [], capabilities });
  } };
}
