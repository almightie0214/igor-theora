import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useOptionalReload, useReloadDraft } from '../../header/ReloadBoundary';
import { Button, IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { ConfirmDialog, SelectionList } from '../../parts/surfaces';
import { useCommitHandlers } from '../settings/fields';
import { catalog, ratios } from './catalog';
import { ColorRange, hasColorDraft, hasColorError } from './ColorControls';
import type { ColorInputDraft, UpdateResult } from './ColorControls';
import { cyclic, declarations, ratioAmount } from './calc/variables';
import type { RatioKey, Scheme, ThemeEdit, ThemeRule } from './calc/variables';
import type { CustomTheme } from './calc/custom';
import { themeCSS } from './calc/custom';
import { sampleColor, themeRules } from './browser';
import { useThemes } from './ThemeServices';
import type { Theme } from './ThemeServices';
import { ThemeSample } from './ThemeSample';
import type { Picking, Selection } from './ThemeSample';
import { Palette, valueText } from './Palette';

type SavedSnapshot = { edit: ThemeEdit; name: string };
type FailedSave = SavedSnapshot & { error: string };

function sameEdit(a: ThemeEdit, b: ThemeEdit) {
  if (a.base !== b.base || a.scheme !== b.scheme) return false;
  const keys = Object.keys(a.vars);
  return keys.length === Object.keys(b.vars).length && keys.every(key => a.vars[key] === b.vars[key]);
}
function saveErrorText(failure: unknown) {
  return t('저장하지 못했습니다. 다시 시도하세요.') + ' ' + String(failure);
}
function initialSnapshot(current: Theme): SavedSnapshot {
  return {
    edit: { base: current.base ?? current.id, scheme: current.scheme, vars: { ...current.vars } },
    name: current.base ? current.name : t('나의 테마'),
  };
}

function useThemeDraft(current: Theme, rules: ThemeRule[]) {
  const service = useThemes(), isCustom = Boolean(current.base);
  const [saved, setSaved] = useState<SavedSnapshot>(() => initialSnapshot(current));
  const [edit, setEdit] = useState<ThemeEdit>(() => saved.edit);
  const [name, setName] = useState(() => saved.name);
  const [failedSave, setFailedSave] = useState<FailedSave | null>(null);
  const [error, setError] = useState('');
  const [colorDrafts, setColorDrafts] = useState<Record<string, ColorInputDraft>>({});
  const savedRef = useRef(saved), editRef = useRef(edit), nameRef = useRef(name), colorDraftsRef = useRef(colorDrafts);
  const reload = useOptionalReload(), reloadBusy = useRef(false);
  useLayoutEffect(() => { reloadBusy.current = Boolean(reload?.busy); colorDraftsRef.current = colorDrafts; });
  // Preview tracks visible display lifetime; draft protection follows React state across Activity hides.
  const paint = useEffectEvent(() => { service.edit(edit); });
  const restore = useEffectEvent(() => { service.edit(); });
  useEffect(() => { paint(); return () => restore(); }, [edit]);
  useReloadDraft(() => failedSave !== null || name !== saved.name || !sameEdit(edit, saved.edit)
    || Object.values(colorDrafts).some(hasColorDraft));

  const getColorDraft = (key: string) => colorDraftsRef.current[key];
  const setColorDraft = (key: string, next: ColorInputDraft | undefined) => {
    const map = { ...colorDraftsRef.current };
    if (!next || (!hasColorDraft(next) && !hasColorError(next))) delete map[key];
    else map[key] = next;
    colorDraftsRef.current = map; setColorDrafts(map);
  };
  const clearAllColorDrafts = () => { colorDraftsRef.current = {}; setColorDrafts({}); };
  const persistCustom = (nextEdit: ThemeEdit, nextName: string): UpdateResult => {
    try {
      service.save({ id: current.id, name: nextName, ...nextEdit, vars: { ...nextEdit.vars } });
      const next = { edit: nextEdit, name: nextName };
      savedRef.current = next; editRef.current = nextEdit; nameRef.current = nextName;
      setSaved(next); setEdit(nextEdit); setName(nextName); setError(''); setFailedSave(null);
      return 'ok';
    } catch (failure) {
      editRef.current = savedRef.current.edit; nameRef.current = savedRef.current.name;
      setEdit(savedRef.current.edit); setName(savedRef.current.name);
      setError(''); setFailedSave({ edit: nextEdit, name: nextName, error: saveErrorText(failure) });
      return 'failed';
    }
  };
  const applyEdit = (nextEdit: ThemeEdit, commit: boolean): UpdateResult => {
    if (isCustom && commit) {
      if (sameEdit(nextEdit, savedRef.current.edit)) {
        editRef.current = savedRef.current.edit; setEdit(savedRef.current.edit); setError('');
        return 'ok';
      }
      return persistCustom(nextEdit, savedRef.current.name);
    }
    editRef.current = nextEdit; setEdit(nextEdit); setError('');
    return 'ok';
  };
  const update = (key: string, value: string, commit: boolean): UpdateResult => {
    const base = isCustom ? savedRef.current.edit : editRef.current;
    const vars = { ...base.vars };
    if (value) vars[key] = value; else delete vars[key];
    if (cyclic(declarations(rules, base.base, base.scheme), vars)) { setError(t('순환')); return 'cycle'; }
    const res = applyEdit({ ...base, vars }, commit);
    if (commit && res === 'ok') setColorDraft(key, undefined);
    return res;
  };
  const selectScheme = (key: string) => {
    const scheme = key as Scheme, base = isCustom ? savedRef.current.edit : editRef.current;
    if (cyclic(declarations(rules, base.base, scheme), base.vars)) { setError(t('순환')); return; }
    applyEdit({ ...base, scheme }, true);
  };
  const changeName = (next: string) => { nameRef.current = next; setName(next); };
  const commitName = (source: 'enter' | 'blur') => {
    if (!isCustom || (source === 'blur' && reloadBusy.current)) return;
    const nextName = nameRef.current.trim() || t('나의 테마');
    if (nextName === savedRef.current.name) { nameRef.current = nextName; setName(nextName); return; }
    persistCustom(savedRef.current.edit, nextName);
  };
  const discardPreview = () => {
    if (!isCustom || sameEdit(editRef.current, savedRef.current.edit)) return;
    editRef.current = savedRef.current.edit; setEdit(savedRef.current.edit);
  };
  const saveCreated = () => {
    try {
      const nextEdit = editRef.current, nextName = nameRef.current.trim() || t('나의 테마');
      service.save({ id: 'custom-' + crypto.randomUUID(), name: nextName, ...nextEdit, vars: { ...nextEdit.vars } });
      const next = { edit: nextEdit, name: nextName };
      savedRef.current = next; setSaved(next); setError(''); setFailedSave(null); clearAllColorDrafts();
    } catch (failure) { setError(saveErrorText(failure)); }
  };
  const cancelCreated = () => {
    editRef.current = savedRef.current.edit; nameRef.current = savedRef.current.name;
    setEdit(savedRef.current.edit); setName(savedRef.current.name); setError(''); clearAllColorDrafts();
  };
  const retry = () => { if (failedSave) persistCustom(failedSave.edit, failedSave.name); };
  const remove = () => service.remove({ ...(current as CustomTheme), name: savedRef.current.name, ...savedRef.current.edit, vars: { ...savedRef.current.edit.vars } });
  const isReloadBusy = () => reloadBusy.current;
  return {
    isCustom, saved, edit, name, error, setError, failedSave, colorDrafts,
    getColorDraft, setColorDraft, isReloadBusy,
    update, selectScheme, changeName, commitName, discardPreview, saveCreated, cancelCreated, retry, remove,
  };
}

export function ThemeEditor({ current, rules: supplied }: { current: Theme; rules?: ThemeRule[] }) {
  const { parts } = catalog(), root = useRef<HTMLDivElement>(null);
  const rules = useMemo(() => supplied ?? themeRules(), [supplied]);
  const draft = useThemeDraft(current, rules);
  const [notice, setNotice] = useState(''), [picking, setPicking] = useState<Picking>(null), [selection, setSelection] = useState<Selection>(null);
  const ratioMoved = useRef<Partial<Record<RatioKey, boolean>>>({}), activeTokenRef = useRef<string | null>(null);
  const declared = declarations(rules, draft.edit.base, draft.edit.scheme);
  const nameHandlers = useCommitHandlers(draft.commitName);
  const onActiveToken = useCallback((key: string | null) => { activeTokenRef.current = key; }, []);
  const shouldClosePopover = () => {
    if (draft.isReloadBusy()) return false;
    const key = activeTokenRef.current;
    return !(key && hasColorError(draft.getColorDraft(key)));
  };
  const changeSelection = (next: Selection) => {
    if (draft.isCustom && selection?.role && (!next || next.role !== selection.role || next.part.id !== selection.part.id)) {
      draft.discardPreview();
    }
    setSelection(next);
  };
  const cancelPick = () => {
    const target = picking?.part.id;
    setPicking(null);
    queueMicrotask(() => root.current?.querySelector<HTMLElement>(`[data-part="${target}"]`)?.focus({ preventScroll: true }));
  };
  const chooseSource = (key: string) => {
    if (!picking) return;
    const value = picking.kind === 'link' ? `var(${key})` : sampleColor(key);
    if (value === null) draft.setError(t('색을 읽을 수 없습니다'));
    else draft.update(picking.target, value, true);
    const { part, role } = picking;
    // Focus the target sample button before opening its palette so FocusScope anchors nodeToRestore there.
    root.current?.querySelector<HTMLElement>(`[data-part="${part.id}"]`)?.focus({ preventScroll: true });
    setPicking(null); setSelection({ part, role });
  };
  useEffect(() => {
    if (!picking) return;
    const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); cancelPick(); } };
    const outside = (event: MouseEvent) => {
      if (!(event.target instanceof Element) || !event.target.closest('.theme-sample,.theme-roles')) cancelPick();
    };
    document.addEventListener('keydown', escape, true); document.addEventListener('click', outside);
    return () => { document.removeEventListener('keydown', escape, true); document.removeEventListener('click', outside); };
  });
  const copy = async () => {
    try { await navigator.clipboard.writeText(themeCSS(draft.name, draft.edit, rules)); setNotice(t('복사됨')); }
    catch (failure) { draft.setError(String(failure)); }
  };
  return <div ref={root} className="theme-editor" data-reload-clean>
    <div className="theme-edit-heading"><TextInput label={t('이름')} value={draft.name} onChange={draft.changeName} {...nameHandlers} />
      <div className="theme-edit-actions">
        {!draft.isCustom && <><Button onPress={() => { draft.cancelCreated(); setSelection(null); setPicking(null); }}>{t('취소')}</Button>
          <Button variant="primary" onPress={draft.saveCreated}>{t('저장')}</Button></>}
        <SmallLabelButton onPress={() => { void copy(); }}>{t('CSS로 복사')}</SmallLabelButton>
        {draft.isCustom && <ConfirmDialog trigger={<IconButton label={t('삭제')} icon="trash" variant="danger" />}
          title={t('정말 삭제')} description={draft.saved.name} confirmLabel={t('삭제')} onConfirm={draft.remove} />}
      </div>
    </div><SelectionList label={t('상태색·그림자 기본값')} selectedKey={draft.edit.scheme}
      items={[{ id: 'light', label: t('라이트') }, { id: 'dark', label: t('다크') }]} onSelectionChange={key => draft.selectScheme(String(key))} />
    {draft.failedSave && <p className="theme-error" role="alert"><span>{draft.failedSave.error}</span>
      <SmallLabelButton onPress={draft.retry}>{t('다시 시도')}</SmallLabelButton>
    </p>}
    {draft.error && <p className="theme-error" role="alert">{draft.error}</p>}{notice && <p role="status">{notice}</p>}
    <div className="theme-ratios">{ratios().map(([key, label]) => {
      const ratioKey = key as RatioKey;
      return <ColorRange key={key} label={label} value={ratioAmount(ratioKey, draft.edit, declared)}
        onChange={value => { ratioMoved.current[ratioKey] = true; draft.update('--mix-' + key, value + '%', false); }}
        onChangeEnd={value => {
          const moved = ratioMoved.current[ratioKey];
          ratioMoved.current[ratioKey] = false;
          if (!moved) return;
          const savedDeclared = declarations(rules, draft.saved.edit.base, draft.saved.edit.scheme);
          if (draft.isCustom && !draft.saved.edit.vars['--mix-' + key] && value === ratioAmount(ratioKey, draft.saved.edit, savedDeclared)) {
            draft.discardPreview();
            return;
          }
          draft.update('--mix-' + key, value + '%', true);
        }} />;
    })}</div>
    <div className="theme-sample-head"><h3>{t('샘플')}</h3>{picking && <p role="status">{picking.kind === 'import' ? t('가져올 부분을 누르세요 · Esc 취소') : t('연결할 부분을 누르세요 · Esc 취소')}</p>}</div>
    <ThemeSample parts={parts} selection={selection} setSelection={changeSelection} picking={picking} chooseSource={chooseSource}
      valueText={key => valueText(key, draft.edit, parts)} shouldClosePopover={shouldClosePopover}
      palette={(key, part, back) => <Palette key={key} token={key} part={part} edit={draft.edit} savedVars={draft.saved.edit.vars}
        colorDrafts={draft.colorDrafts} getColorDraft={draft.getColorDraft} setColorDraft={draft.setColorDraft} onActiveToken={onActiveToken}
        declared={declared} rules={rules} isCustom={draft.isCustom} update={draft.update} onDiscard={draft.discardPreview} back={back}
        startPick={(kind, target) => { setSelection(null); setPicking({ kind, target, part, role: target }); }} />} />
  </div>;
}
