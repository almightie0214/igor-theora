import { useLayoutEffect, useState } from 'react';
import { t } from '../../app/language';
import { SmallLabelButton } from '../../parts/controls';
import { ColorControls } from './ColorControls';
import type { ColorInputDraft, UpdateResult } from './ColorControls';
import { catalog, roleNames } from './catalog';
import type { Part } from './catalog';
import { followers, labelMode, linkedKey, mode, paletteColors, partDefault, sourceRule } from './calc/variables';
import type { ThemeEdit, ThemeRule, Variables } from './calc/variables';
import { sampleColor } from './browser';

export function roleTitle(key: string, parts: Part[]) {
  for (const part of parts) {
    const role = Object.keys(part.roles).find(role => part.roles[role] === key);
    if (role) return part.name + ' ' + t(roleNames[role]);
  }
  return key;
}
export function valueText(key: string, edit: ThemeEdit, parts: Part[]) {
  const linked = linkedKey(key, edit.vars);
  return linked ? t('연결 · {0} {1}', roleTitle(linked, parts), '').trim() : edit.vars[key] ?? t('자동');
}
function sourceText(key: string, edit: ThemeEdit, declared: Variables) {
  const { tokens } = catalog(), name = (key: string) => tokens.find(token => token.key === key)?.name ?? key;
  const source = sourceRule(key, tokens.map(token => token.key), edit, declared);
  if (typeof source === 'string') return name(source);
  if (source) return `${name(source.source)} ${source.amount}% · ${source.target === 'transparent' ? t('투명') : name(source.target)}`;
  return t('테마 값');
}
function paletteInfo(key: string, part: Part, edit: ThemeEdit, declared: Variables) {
  const { tokens, parts } = catalog(), shared = !key.startsWith('--p-');
  // The palette follows the token: a shared-color jump may leave the part that opened it.
  const owner = parts.find(item => Object.values(item.roles).includes(key)) ?? part;
  const role = Object.keys(owner.roles).find(role => owner.roles[role] === key);
  const isLabel = key.endsWith('-label') || !!role && owner.badgeText && role === 'text';
  const chosen = isLabel ? labelMode(key, edit.vars) : mode(key, edit.vars), source = partDefault(key, declared);
  const name = shared ? t('공통 색') + ' · ' + (tokens.find(token => token.key === key)?.name ?? sourceText(key, edit, declared))
    : owner.name + ' · ' + t(roleNames[role!]);
  let origin = '';
  if (chosen === 'auto') origin = shared ? sourceText(key, edit, declared)
    : source ? t("공통 색 '{0}'을 따름", sourceText(key, edit, declared)) : t('기본값 {0}', declared[key] ?? '');
  if (chosen === 'link') origin = valueText(key, edit, parts);
  return { shared, isLabel, chosen, source, name, origin };
}
function modeOptions(isLabel: boolean, shared: boolean) {
  if (isLabel) return [['auto', t('자동')], ['black', t('검정')], ['white', t('흰색')]];
  return [['auto', t('자동')], ['direct', t('직접')], ['import', t('가져오기')], ...(!shared ? [['link', t('연결')]] : [])];
}
function Followers({ token, edit, declared }: { token: string; edit: ThemeEdit; declared: Variables }) {
  const { parts } = catalog();
  const names = followers(token, parts.flatMap(part => Object.values(part.roles)), declared, edit.vars).map(key => roleTitle(key, parts));
  const following = names.slice(0, 4).join(' · ') + (names.length > 4 ? ' · ' + t('외 {0}곳', names.length - 4) : '');
  return following ? <p>{t('같이 바뀜 · {0}', following)}</p> : null;
}
export function Palette({ token, part, edit, savedVars, colorDrafts, getColorDraft, setColorDraft, onActiveToken, declared, rules, isCustom, update, onDiscard, startPick, back }: {
  token: string; part: Part; edit: ThemeEdit; savedVars: Variables;
  colorDrafts: Readonly<Record<string, ColorInputDraft>>;
  getColorDraft: (key: string) => ColorInputDraft | undefined;
  setColorDraft: (key: string, next: ColorInputDraft | undefined) => void;
  onActiveToken: (key: string | null) => void;
  declared: Variables; rules: ThemeRule[]; isCustom: boolean; back?: () => void;
  update: (key: string, value: string, commit: boolean) => UpdateResult; onDiscard: () => void;
  startPick: (kind: 'import' | 'link', key: string) => void;
}) {
  const [sharedKey, setSharedKey] = useState(''), [error, setError] = useState('');
  // Shared color navigation is local to this palette; the target is passed explicitly to the editor.
  const key = sharedKey || token, info = paletteInfo(key, part, edit, declared);
  useLayoutEffect(() => {
    onActiveToken(key);
    return () => onActiveToken(null);
  }, [key, onActiveToken]);
  const choose = (value: string, commit: boolean) => {
    const res = update(key, value, commit);
    setError(res === 'cycle' ? t('순환') : '');
    return res;
  };
  const setMode = (next: string) => {
    if (next === 'import' || next === 'link') { startPick(next, key); return; }
    if (next === info.chosen) return;
    let value = next === 'auto' ? '' : next === 'black' ? '#000000' : next === 'white' ? '#ffffff' : edit.vars[key] || '#000000';
    if (next === 'direct' && linkedKey(key, edit.vars)) {
      const sampled = sampleColor(key);
      if (sampled === null) { setError(t('색을 읽을 수 없습니다')); return; }
      value = sampled;
    }
    choose(value, true);
  };
  return <>{back && <SmallLabelButton aria-label={t('뒤로')} onPress={back}>{t('뒤로')}</SmallLabelButton>}<h3>{info.name}</h3><div className="theme-modes">
    {modeOptions(info.isLabel, info.shared).map(([id, label]) => <SmallLabelButton key={id} aria-pressed={info.chosen === id} onPress={() => setMode(id)}>{label}</SmallLabelButton>)}
  </div>{info.origin && <p>{info.origin}</p>}
    {!info.shared && info.chosen === 'auto' && info.source && <SmallLabelButton onPress={() => setSharedKey(info.source!)}>{t('공통 색 바꾸기')}</SmallLabelButton>}
    <Followers token={key} edit={edit} declared={declared} />
    {info.chosen === 'direct' && <code className="theme-raw">{edit.vars[key]}</code>}
    {error && <p role="alert">{error}</p>}
    {!info.isLabel && info.chosen === 'direct' && <ColorControls key={key} value={edit.vars[key]} savedValue={savedVars[key]}
      draft={colorDrafts[key]} getDraft={() => getColorDraft(key)} setDraft={next => setColorDraft(key, next)}
      colors={paletteColors(rules)} isCustom={isCustom} choose={choose} onDiscard={onDiscard} />}
  </>;
}
