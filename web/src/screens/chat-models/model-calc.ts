import type { LanguageModule } from '../../app/language';
import type { ChatContext, ModelCapability, ModelCatalog, ModelChoice, ModelProvider, ModelSettings } from './types';

const effortOrder = ['none', 'low', 'medium', 'high', 'xhigh', 'max'];
const modelLevels = (capability: ModelCapability) => effortOrder.filter(level => capability.reasoning_efforts?.includes(level));
const fastTier = (capability: ModelCapability) => capability.service_tiers?.find(tier => tier.id === 'priority' || tier.name?.toLowerCase() === 'fast');
const sameModel = (a: ModelChoice | null, b: ModelChoice) => a?.provider === b.provider && a.model === b.model;

// A new room uses the last pick; an existing room never inherits that pick.
// knownStart is the caller's latest local pick when a settings read is stale.
export function initialModel(settings: ModelSettings, chat?: { readonly model?: ModelChoice | null } | null,
  knownStart: ModelChoice | null | undefined = settings.design_model): ModelChoice | null {
  const model = (chat ? chat.model : knownStart) || settings.roles.reviewer?.[0];
  return model ? { ...model } : null;
}

export function modelCapability(models: ModelCatalog, model: ModelChoice | null): ModelCapability {
  if (!model || models.status?.[model.provider]?.ok === false) return {};
  const found = models[model.provider]?.find(item => item.id === model.model);
  return found?.capability_lookup_failed ? {} : found || {};
}

export function modelOptions(providers: readonly ModelProvider[], models: ModelCatalog, selected: ModelChoice | null, query = '') {
  const search = query.toLowerCase();
  return providers.filter(provider => provider.connected).flatMap(provider => {
    const names = new Set((models[provider.id] || []).map(item => item.id));
    if (selected?.provider === provider.id) names.add(selected.model);
    const options = [...names].sort().map(model => ({
      provider: provider.id, model, value: `${provider.id}:${model}`, label: `${provider.id} / ${model}`,
      selected: sameModel(selected, { provider: provider.id, model }),
    })).filter(option => option.label.toLowerCase().includes(search));
    return options.length ? [{ provider: provider.id, name: provider.name, options }] : [];
  });
}

export function chooseModel(target: Pick<ModelChoice, 'provider' | 'model'>, previous: ModelChoice | null, settings: ModelSettings) {
  const saved = Object.values(settings.roles).flat().find(role => sameModel(role, target));
  const stored = saved || (sameModel(previous, target) ? previous : null);
  const capability = modelCapability(settings.models, target);
  const effort = stored?.effort || previous?.effort || '';
  const tier = stored?.service_tier || (Array.isArray(capability.service_tiers) ? previous?.service_tier : '') || '';
  // Admission resolves the new window; neither another role nor the previous choice owns it.
  const model = { provider: target.provider, model: target.model, effort, service_tier: tier, context_tokens: 0 };
  return adjustSelection(model, capability, stored?.effort);
}

function adjustSelection(model: ModelChoice & { effort: string; service_tier: string }, capability: ModelCapability, storedEffort?: string) {
  const levels = modelLevels(capability);
  let effort = model.effort, tier = model.service_tier, adjusted = false;
  if (levels.length && !levels.includes(effort) && !storedEffort) {
    effort = levels.includes('high') ? 'high' : levels[0];
    adjusted = true;
  }
  if (Array.isArray(capability.service_tiers) && tier && tier !== 'default' && !capability.service_tiers.some(item => item.id === tier)) {
    tier = 'default';
    adjusted = true;
  }
  return {
    model: { ...model, effort, service_tier: tier },
    note: adjusted ? '이 모델의 지원에 맞춰 다음 전송 설정을 기본값으로 바꿨습니다.' : '',
  };
}

export function effortDisplay(models: ModelCatalog, model: ModelChoice | null) {
  const capability = modelCapability(models, model), levels = modelLevels(capability);
  const effort = model?.effort || '', fast = fastTier(capability);
  const note = !Array.isArray(capability.reasoning_efforts) ? '지원 미확인'
    : !levels.length ? '강도 미지원' : !levels.includes(effort) ? '지원 목록에 없음' : '';
  const fastOn = !!fast && model?.service_tier === fast.id;
  return {
    levels, index: Math.max(0, levels.indexOf(effort)), disabled: !levels.length, note, fast, fastOn,
    savedTier: model?.service_tier && model.service_tier !== 'default' && !fastOn ? model.service_tier : '',
  };
}

export function chooseEffort(model: ModelChoice | null, models: ModelCatalog, index: number): ModelChoice | null {
  const value = modelLevels(modelCapability(models, model))[index];
  return model && value ? { ...model, effort: value, context_tokens: 0 } : model;
}

export function toggleFast(model: ModelChoice | null, models: ModelCatalog): ModelChoice | null {
  const fast = fastTier(modelCapability(models, model));
  return model && fast ? { ...model, service_tier: model.service_tier === fast.id ? 'default' : fast.id, context_tokens: 0 } : model;
}

const count = (value: number) => value >= 1000000 ? (value / 1000000).toFixed(1).replace(/\.0$/, '') + 'M'
  : value >= 1000 ? (value / 1000).toFixed(1) + 'k' : String(value || 0);

function contextValue(chat: ChatContext | null | undefined, window: number, t: LanguageModule['t']) {
  if (!chat?.context_model) return window > 0 ? `— / ${count(window)}` : t('측정값 없음');
  if (chat.context_window <= 0) return `${count(chat.context_used)} / ${t('창 크기 미확인')}`;
  if (!Number.isFinite(chat.context_used) || chat.context_used < 0) return t('측정값 없음');
  return `${count(chat.context_used)} / ${count(chat.context_window)}`;
}

function contextGauge(chat: ChatContext | null | undefined) {
  const measured = !!chat?.context_model && chat.context_window > 0;
  const percent = measured ? chat.context_used / chat.context_window * 100 : 0;
  const rounded = Math.round(percent);
  return {
    ratio: measured ? `${rounded}%` : '', fill: Math.max(0, Math.min(100, rounded)),
    tone: rounded >= 90 ? 'critical' : rounded >= 75 ? 'warning' : '',
  };
}

export function contextDisplay(model: ModelChoice | null, models: ModelCatalog, chat: ChatContext | null | undefined, t: LanguageModule['t']) {
  const choice = model ? `${model.provider}/${model.model}` : '';
  const selectedWindow = model?.context_tokens || 0;
  const window = selectedWindow > 0 ? selectedWindow : modelCapability(models, model).context_tokens || 0;
  const value = contextValue(chat, window, t);
  const measured = !!chat?.context_model;
  const gauge = contextGauge(chat);
  const ratioValue = value + (gauge.ratio ? ' · ' + gauge.ratio : '');
  const source = measured ? t('마지막 완료 요청 · 턴 {0} · {1}', chat.context_turn, chat.context_model) : t('측정값 없음');
  const mismatch = measured && choice !== chat.context_model;
  const note = (mismatch ? t('선택 모델 컨텍스트: 다음 요청에서 확인 · ') : '') + source;
  return {
    value, ...gauge, note, mismatch,
    description: t('컨텍스트') + ' · ' + ratioValue + ' · ' + note,
    modelLabel: t('모델 {0} · 추론 {1} · 컨텍스트 {2}', choice, model?.effort || t('선택 없음'), ratioValue),
  };
}
