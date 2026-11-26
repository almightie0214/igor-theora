import { useEffect, useRef, useState } from 'react';
import { useFocusManager } from 'react-aria';
import { Dialog, DialogTrigger, Input, Label, TextField } from 'react-aria-components';
import { t } from '../../app/language';
import { Checkbox, IconButton, SmallLabelButton } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { useCommitHandlers } from '../settings/fields';
import { isActiveSave, message } from '../settings/SettingsController';
import type { SettingsController } from '../settings/SettingsController';
import { useModels, useRoleSettings } from './settings';
import { ability, effortOrder, findModel, splitKey, validWindow } from './model';
import type { Item, RoleSettings } from './model';
import { useModelSave } from './Models';
import type { BoundForm } from './Models';
import { Read } from './reading';

type Measurement = { context_tokens?: number; reasoning_efforts?: string[]; window_error?: string; efforts_error?: string };
export const modelWindowFormId = (modelKey: string) => `model-window:${modelKey}`;
export function ModelEditor({ modelKey, part, expanded }: { modelKey: string; part: 'window' | 'efforts'; expanded: boolean }) {
  const [open, setOpen] = useState(false);
  if (!expanded && open) setOpen(false);
  return <DialogTrigger isOpen={open && expanded} onOpenChange={setOpen}>
    <IconButton icon="pencil" label={part === 'window' ? t('창 지정') : t('지원 강도 지정')} />
    <SurfacePopover><Dialog className="surface-popover-dialog" aria-label={splitKey(modelKey).model}>
      {open && <EditFields modelKey={modelKey} />}
    </Dialog></SurfacePopover>
  </DialogTrigger>;
}
function activeModelsSave(controller: SettingsController) {
  const entry = controller.getSnapshot().saves.get('models');
  return isActiveSave(entry) ? entry : undefined;
}
function pendingWindowTokens(controller: SettingsController, modelKey: string): number | undefined {
  const active = activeModelsSave(controller);
  const caps = active?.payload.capabilities as Record<string, { context_tokens?: number }> | undefined;
  return caps?.[modelKey]?.context_tokens;
}
function commitWindowDraft(
  controller: SettingsController, modelKey: string,
  update: (patch: Partial<Item>, bind?: BoundForm) => void,
) {
  const formId = modelWindowFormId(modelKey);
  const form = controller.form<string>(formId);
  if (!form || !validWindow(form.value)) return;
  const nextTokens = Number(form.value);
  const active = activeModelsSave(controller);
  if (active && pendingWindowTokens(controller, modelKey) === nextTokens) {
    controller.attachForm('models', form.generation, formId);
    return;
  }
  update({ context_tokens: nextTokens }, { id: formId, generation: form.generation });
}
function useWindowDraft(modelKey: string) {
  const { controller } = useSettings(), formId = modelWindowFormId(modelKey);
  return {
    formId,
    raw: controller.form<string>(formId)?.value,
    setRaw: (text: string | undefined) => {
      if (text === undefined) controller.clearForm(formId);
      else controller.edit(formId, text);
    },
  };
}
function EditFields({ modelKey }: { modelKey: string }) {
  const settings = useRoleSettings(), { live, providers } = useModels(), { controller } = useSettings(), save = useModelSave();
  const target = splitKey(modelKey), value = ability(live, settings.models ?? {}, modelKey), focus = useFocusManager();
  const [busy, setBusy] = useState(''), [errors, setErrors] = useState<string[]>([]);
  const { formId, raw, setRaw } = useWindowDraft(modelKey);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const update = (patch: Partial<Item>, bind?: BoundForm) => save(undefined, modelKey, patch, bind);
  const bindCurrent = (): BoundForm | undefined => {
    const form = controller.form<string>(formId);
    return form ? { id: formId, generation: form.generation } : undefined;
  };
  const savedText = value.context_tokens > 0 ? String(value.context_tokens) : '';
  const typeWindow = (next: string) => {
    const authoritative = (controller.savedData() as RoleSettings | null)?.models ?? settings.models ?? {};
    const authTokens = ability(live, authoritative, modelKey).context_tokens;
    const authText = authTokens > 0 ? String(authTokens) : '';
    setRaw(next === authText && next === savedText ? undefined : next);
  };
  const windowHandlers = useCommitHandlers(() => commitWindowDraft(controller, modelKey, update));
  const measure = async (part: 'window' | 'efforts') => {
    if (request.current) return;
    focus?.focusFirst();
    const abort = new AbortController(); request.current = abort; setBusy(part); setErrors([]);
    try {
      const result = await controller.track(controller.api.post<Measurement>('/settings/models/measure', { ...target, window: part === 'window', efforts: part === 'efforts' }, { signal: abort.signal }));
      if (abort.signal.aborted) return;
      setErrors([result.window_error, result.efforts_error].filter((error): error is string => !!error));
      if (part === 'window' && !result.window_error && typeof result.context_tokens === 'number' && result.context_tokens > 0) {
        setRaw(String(result.context_tokens)); update({ context_tokens: result.context_tokens }, bindCurrent());
      }
      if (part === 'efforts' && !result.efforts_error && Array.isArray(result.reasoning_efforts)) update({ reasoning_efforts: result.reasoning_efforts });
    } catch (failure) { if (!abort.signal.aborted) setErrors([message(failure)]); }
    finally { if (!abort.signal.aborted) { setBusy(''); request.current = null; } }
  };
  const text = raw ?? savedText;
  const invalid = !validWindow(text);
  return <div className="model-edit-fields"><Read text={target.model} /><small>{target.provider}</small>
    {value.windowPart && <TextField className="control-field" isDisabled={!!busy} isInvalid={invalid}>
      <Label className="control-label">{t('{0} 컨텍스트 창 (토큰)', target.model)}</Label><Input className="control-input" inputMode="numeric" value={text}
        placeholder={String(findModel(live, modelKey)?.context_tokens || '')} onChange={event => typeWindow(event.currentTarget.value)} {...windowHandlers} />
      {invalid && <p role="alert">{t('창 지정')}</p>}
    </TextField>}
    {value.effortPart && <fieldset className="model-efforts"><legend>{t('지원 강도')}</legend>{effortOrder.map(level => <Checkbox key={level} className="model-checkbox" isDisabled={!!busy}
      isSelected={!!value.reasoning_efforts?.includes(level)} onChange={on => update({ reasoning_efforts: effortOrder.filter(item => item === level ? on : value.reasoning_efforts?.includes(item)) })}>
      {level}</Checkbox>)}</fieldset>}
    {errors.map(error => <p key={error} role="alert" className="settings-error">{t('측정 실패 ({0})', error)}</p>)}
    <div className="models-tools">{!providers.find(provider => provider.id === target.provider)?.cli && <>
      {value.windowPart && <SmallLabelButton isBusy={busy === 'window'} isDisabled={!!busy} onPress={() => { void measure('window'); }}>{busy === 'window' ? t('측정 중…') : t('창 측정')}</SmallLabelButton>}
      {value.effortPart && <SmallLabelButton isBusy={busy === 'efforts'} isDisabled={!!busy} onPress={() => { void measure('efforts'); }}>{busy === 'efforts' ? t('측정 중…') : t('강도 측정')}</SmallLabelButton>}
    </>}<SmallLabelButton isDisabled={!!busy} onPress={() => {
      if (value.windowPart) setRaw(''); setErrors([]);
      update({ ...(value.windowPart ? { context_tokens: 0 } : {}), ...(value.effortPart ? { reasoning_efforts: [] } : {}) }, value.windowPart ? bindCurrent() : undefined);
    }}>{t('지우기')}</SmallLabelButton></div>
  </div>;
}
