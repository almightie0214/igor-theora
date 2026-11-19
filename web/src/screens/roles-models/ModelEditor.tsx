import { useEffect, useRef, useState } from 'react';
import { useFocusManager } from 'react-aria';
import { Checkbox, Dialog, DialogTrigger, Input, Label, TextField } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, IconButton, SmallLabelButton } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import { useSettings } from '../settings/contract';
import { message } from '../settings/SettingsController';
import { useModels, useRoleSettings } from './settings';
import { ability, effortOrder, findModel, splitKey, validWindow } from './model';
import type { Item } from './model';
import { useModelSave } from './Models';
import { Read } from './reading';

type Measurement = { context_tokens?: number; reasoning_efforts?: string[]; window_error?: string; efforts_error?: string };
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
function useWindowDraft(modelKey: string) {
  const { controller } = useSettings();
  return {
    raw: controller.form<Record<string, string>>('models')?.value[modelKey],
    setRaw: (text: string) => controller.edit('models', { ...controller.form<Record<string, string>>('models')?.value, [modelKey]: text }),
  };
}
function EditFields({ modelKey }: { modelKey: string }) {
  const settings = useRoleSettings(), { live, providers } = useModels(), { controller } = useSettings(), save = useModelSave();
  const target = splitKey(modelKey), value = ability(live, settings.models ?? {}, modelKey), focus = useFocusManager();
  const [busy, setBusy] = useState(''), [errors, setErrors] = useState<string[]>([]);
  const { raw, setRaw } = useWindowDraft(modelKey);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const update = (patch: Partial<Item>) => save(settings.models_shown ?? [], modelKey, patch);
  const typeWindow = (text: string) => {
    setRaw(text);
    if (validWindow(text)) update({ context_tokens: Number(text) });
  };
  const measure = async (part: 'window' | 'efforts') => {
    if (request.current) return;
    focus?.focusFirst();
    const abort = new AbortController(); request.current = abort; setBusy(part); setErrors([]);
    try {
      const result = await controller.track(controller.api.post<Measurement>('/settings/models/measure', { ...target, window: part === 'window', efforts: part === 'efforts' }, { signal: abort.signal }));
      if (abort.signal.aborted) return;
      setErrors([result.window_error, result.efforts_error].filter((error): error is string => !!error));
      if (part === 'window' && !result.window_error && typeof result.context_tokens === 'number' && result.context_tokens > 0) {
        setRaw(String(result.context_tokens)); update({ context_tokens: result.context_tokens });
      }
      if (part === 'efforts' && !result.efforts_error && Array.isArray(result.reasoning_efforts)) update({ reasoning_efforts: result.reasoning_efforts });
    } catch (failure) { if (!abort.signal.aborted) setErrors([message(failure)]); }
    finally { if (!abort.signal.aborted) { setBusy(''); request.current = null; } }
  };
  const text = raw ?? (value.context_tokens > 0 ? String(value.context_tokens) : '');
  const invalid = !validWindow(text);
  return <div className="model-edit-fields"><Read text={target.model} /><small>{target.provider}</small>
    {value.windowPart && <TextField className="control-field" isDisabled={!!busy} isInvalid={invalid}>
      <Label className="control-label">{t('{0} 컨텍스트 창 (토큰)', target.model)}</Label><Input className="control-input" inputMode="numeric" value={text}
        placeholder={String(findModel(live, modelKey)?.context_tokens || '')} onChange={event => typeWindow(event.currentTarget.value)} />
      {invalid && <p role="alert">{t('창 지정')}</p>}
    </TextField>}
    {value.effortPart && <fieldset className="model-efforts"><legend>{t('지원 강도')}</legend>{effortOrder.map(level => <Checkbox key={level} className="model-checkbox" isDisabled={!!busy}
      isSelected={!!value.reasoning_efforts?.includes(level)} onChange={on => update({ reasoning_efforts: effortOrder.filter(item => item === level ? on : value.reasoning_efforts?.includes(item)) })}>
      <span className="model-checkbox-mark"><Icon name="check" /></span>{level}</Checkbox>)}</fieldset>}
    {errors.map(error => <p key={error} role="alert" className="settings-error">{t('측정 실패 ({0})', error)}</p>)}
    <div className="models-tools">{!providers.find(provider => provider.id === target.provider)?.cli && <>
      {value.windowPart && <SmallLabelButton isBusy={busy === 'window'} isDisabled={!!busy} onPress={() => { void measure('window'); }}>{busy === 'window' ? t('측정 중…') : t('창 측정')}</SmallLabelButton>}
      {value.effortPart && <SmallLabelButton isBusy={busy === 'efforts'} isDisabled={!!busy} onPress={() => { void measure('efforts'); }}>{busy === 'efforts' ? t('측정 중…') : t('강도 측정')}</SmallLabelButton>}
    </>}<SmallLabelButton isDisabled={!!busy} onPress={() => {
      setRaw(''); setErrors([]); update({ ...(value.windowPart ? { context_tokens: 0 } : {}), ...(value.effortPart ? { reasoning_efforts: [] } : {}) });
    }}>{t('지우기')}</SmallLabelButton></div>
  </div>;
}
