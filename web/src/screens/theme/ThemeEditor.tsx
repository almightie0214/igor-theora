import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useOptionalReload, useReloadDraft } from '../../header/ReloadBoundary';
import { Button, IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { ConfirmDialog, SelectionList } from '../../parts/surfaces';
import { catalog, ratios } from './catalog';
import type { Part } from './catalog';
import { ColorRange, hasColorDraft, hasColorError, resolveColorDraft, useTextCommit } from './ColorControls';
import type { ColorInputDraft, UpdateResult } from './ColorControls';
import { cyclic, declarations, partDefault, ratioAmount } from './calc/variables';
import type { RatioKey, Scheme, ThemeEdit, ThemeRule, Variables } from './calc/variables';
import type { CustomTheme } from './calc/custom';
import { themeCSS } from './calc/custom';
import { sampleColor, themeRules } from './browser';
import { useThemes } from './ThemeServices';
import type { SelectResult, Theme } from './ThemeServices';
import { ThemeSample } from './ThemeSample';
import type { Picking, Selection } from './ThemeSample';
import { Palette, valueText } from './Palette';

type SavedSnapshot = { edit: ThemeEdit; name: string };
type SaveScope = 'edit' | 'name' | 'all';
type FailedSave = SavedSnapshot & { scope: SaveScope; error: string };

function collectValidColorEdits(drafts: Record<string, ColorInputDraft>, base: ThemeEdit, rules: ThemeRule[]) {
  const vars = { ...base.vars }, settledKeys: string[] = [];
  const declared = declarations(rules, base.base, base.scheme);
  for (const key of Object.keys(drafts)) {
    const settled = resolveColorDraft(drafts[key], base.vars[key] ?? '#000000');
    if (settled.invalid || settled.value === undefined) continue;
    const candidate = { ...vars, [key]: settled.value };
    if (cyclic(declared, candidate)) continue;
    vars[key] = settled.value;
    settledKeys.push(key);
  }
  return { nextEdit: settledKeys.length ? { ...base, vars } : base, settledKeys };
}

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
function tokenOwnerPart(parts: Part[], key: string, declared: Variables) {
  return parts.find(part => Object.values(part.roles).includes(key))
    ?? parts.find(part => Object.values(part.roles).some(role => partDefault(role, declared) === key))
    ?? parts[0];
}

function useColorDraftMap() {
  const [map, setMap] = useState<Record<string, ColorInputDraft>>({});
  const ref = useRef(map);
  useLayoutEffect(() => { ref.current = map; });
  const get = (key: string) => ref.current[key];
  const set = (key: string, next: ColorInputDraft | undefined) => {
    const copy = { ...ref.current };
    if (!next || (!hasColorDraft(next) && !hasColorError(next))) delete copy[key];
    else copy[key] = next;
    ref.current = copy; setMap(copy);
  };
  const clearAll = () => { ref.current = {}; setMap({}); };
  const validate = (key: string, baseHex: string, discard: () => void) => {
    const current = ref.current[key];
    if (!current) return true;
    const settled = resolveColorDraft(current, baseHex);
    if (!settled.invalid) return true;
    set(key, settled.nextDraft); discard();
    return false;
  };
  const settle = (key: string, baseHex: string, commit: (key: string, value: string) => UpdateResult, discard: () => void) => {
    const settled = resolveColorDraft(ref.current[key], baseHex);
    if (settled.invalid) { set(key, settled.nextDraft); discard(); return false; }
    if (settled.value === undefined) { discard(); return true; }
    const res = commit(key, settled.value);
    if (res === 'failed') { set(key, undefined); return false; }
    if (res === 'cycle') { discard(); return false; }
    return true;
  };
  const settleAll = (baseVars: Record<string, string>, commit: (key: string, value: string) => UpdateResult, discard: () => void) => {
    let ok = true, invalidKey: string | null = null;
    for (const key of Object.keys(ref.current)) {
      if (settle(key, baseVars[key] ?? '#000000', commit, discard)) continue;
      ok = false;
      if (!invalidKey && hasColorError(ref.current[key])) invalidKey = key;
    }
    return { ok, invalidKey };
  };
  return { map, ref, get, set, clearAll, validate, settle, settleAll };
}
function saveScope(editChanged: boolean, nameChanged: boolean): SaveScope {
  if (editChanged && nameChanged) return 'all';
  return editChanged ? 'edit' : 'name';
}
function useThemeFlush({ isCustom, rules, colors, savedRef, nameRef, failedSaveRef, persistCustom, retry }: {
  isCustom: boolean; rules: ThemeRule[];
  colors: ReturnType<typeof useColorDraftMap>;
  savedRef: { current: SavedSnapshot }; nameRef: { current: string };
  failedSaveRef: { current: FailedSave | null };
  persistCustom: (nextEdit: ThemeEdit, nextName: string, scope: SaveScope) => UpdateResult;
  retry: () => UpdateResult;
}) {
  const { registerBeforeSelect } = useThemes(), retryRef = useRef(retry);
  useLayoutEffect(() => { retryRef.current = retry; });
  const retrySaved = (): SelectResult => {
    if (retryRef.current() === 'ok' && !failedSaveRef.current) return { ok: true };
    return { ok: false, error: failedSaveRef.current?.error ?? '', retry: retrySaved };
  };
  const blocked = (): SelectResult => (
    failedSaveRef.current ? { ok: false, error: failedSaveRef.current.error, retry: retrySaved } : { ok: true }
  );
  const flushCustom = useEffectEvent((): SelectResult => {
    if (!isCustom) return { ok: true };
    const { nextEdit, settledKeys } = collectValidColorEdits(colors.ref.current, savedRef.current.edit, rules);
    const editChanged = settledKeys.length > 0 && !sameEdit(nextEdit, savedRef.current.edit);
    const nextName = nameRef.current.trim() || t('나의 테마'), nameChanged = nextName !== savedRef.current.name;
    if (editChanged || nameChanged) {
      persistCustom(nextEdit, nextName, saveScope(editChanged, nameChanged));
      for (const key of settledKeys) colors.set(key, undefined);
    }
    return blocked();
  });
  useEffect(() => (isCustom ? registerBeforeSelect(() => flushCustom()) : undefined), [isCustom, registerBeforeSelect]);
}

function useThemePreview(edit: ThemeEdit) {
  const service = useThemes();
  // Preview tracks visible display lifetime; draft protection follows React state across Activity hides.
  const paint = useEffectEvent(() => { service.edit(edit); });
  const restore = useEffectEvent(() => { service.edit(); });
  useEffect(() => { paint(); return () => restore(); }, [edit]);
}

function useThemeDraft(current: Theme, rules: ThemeRule[]) {
  const service = useThemes(), isCustom = Boolean(current.base);
  const [saved, setSaved] = useState<SavedSnapshot>(() => initialSnapshot(current));
  const [edit, setEdit] = useState<ThemeEdit>(() => saved.edit), [name, setName] = useState(() => saved.name);
  const [failedSave, setFailedSave] = useState<FailedSave | null>(null), [error, setError] = useState('');
  const colors = useColorDraftMap(), savedRef = useRef(saved), editRef = useRef(edit), nameRef = useRef(name);
  const failedSaveRef = useRef<FailedSave | null>(null);
  const reload = useOptionalReload(), reloadBusy = useRef(false);
  useLayoutEffect(() => { reloadBusy.current = Boolean(reload?.busy); });
  useThemePreview(edit);
  useReloadDraft(() => failedSave !== null || name !== saved.name || !sameEdit(edit, saved.edit)
    || Object.values(colors.map).some(hasColorDraft));
  const baseEdit = () => (isCustom ? savedRef.current.edit : editRef.current);
  const syncScope = (scope: SaveScope, nextEdit: ThemeEdit, nextName: string) => {
    if (scope !== 'name') { editRef.current = nextEdit; setEdit(nextEdit); }
    if (scope !== 'edit') { nameRef.current = nextName; setName(nextName); }
  };
  const setFailed = (next: FailedSave | null) => { failedSaveRef.current = next; setFailedSave(next); };
  const persistCustom = (nextEdit: ThemeEdit, nextName: string, scope: SaveScope): UpdateResult => {
    try {
      service.save({ id: current.id, name: nextName, ...nextEdit, vars: { ...nextEdit.vars } });
      const next = { edit: nextEdit, name: nextName };
      savedRef.current = next; setSaved(next); syncScope(scope, nextEdit, nextName);
      setError('');
      setFailed(failedSaveRef.current && scope !== 'all' && failedSaveRef.current.scope !== scope ? failedSaveRef.current : null);
      return 'ok';
    } catch (failure) {
      syncScope(scope, savedRef.current.edit, savedRef.current.name);
      if (scope !== 'name') service.edit(savedRef.current.edit);
      setError(''); setFailed({ edit: nextEdit, name: nextName, scope, error: saveErrorText(failure) });
      return 'failed';
    }
  };
  const applyEdit = (nextEdit: ThemeEdit, commit: boolean): UpdateResult => {
    if (isCustom && commit) {
      if (sameEdit(nextEdit, savedRef.current.edit)) { syncScope('edit', savedRef.current.edit, savedRef.current.name); setError(''); return 'ok'; }
      return persistCustom(nextEdit, savedRef.current.name, 'edit');
    }
    editRef.current = nextEdit; setEdit(nextEdit); setError('');
    return 'ok';
  };
  const update = (key: string, value: string, commit: boolean): UpdateResult => {
    const base = baseEdit(), vars = { ...base.vars };
    if (value) vars[key] = value; else delete vars[key];
    if (cyclic(declarations(rules, base.base, base.scheme), vars)) { setError(t('순환')); return 'cycle'; }
    const res = applyEdit({ ...base, vars }, commit);
    if (commit && res === 'ok') colors.set(key, undefined);
    return res;
  };
  const selectScheme = (key: string) => {
    const scheme = key as Scheme, base = baseEdit();
    if (cyclic(declarations(rules, base.base, scheme), base.vars)) { setError(t('순환')); return; }
    applyEdit({ ...base, scheme }, true);
  };
  const changeName = (next: string) => { nameRef.current = next; setName(next); };
  const commitName = (source: 'enter' | 'blur') => {
    if (!isCustom || (source === 'blur' && reloadBusy.current)) return;
    const nextName = nameRef.current.trim() || t('나의 테마');
    if (nextName === savedRef.current.name) { changeName(nextName); return; }
    persistCustom(savedRef.current.edit, nextName, 'name');
  };
  const discardPreview = () => {
    if (!isCustom || sameEdit(editRef.current, savedRef.current.edit)) return;
    syncScope('edit', savedRef.current.edit, savedRef.current.name);
  };
  const baseColor = (key: string) => baseEdit().vars[key] ?? '#000000';
  const settleColorDraft = (key: string) => colors.settle(key, baseColor(key), (k, v) => update(k, v, true), discardPreview);
  const validateColorDraft = (key: string) => colors.validate(key, baseColor(key), discardPreview);
  const saveCreated = (): string | null => {
    const settled = colors.settleAll(editRef.current.vars, (k, v) => update(k, v, true), discardPreview);
    if (!settled.ok) return settled.invalidKey;
    try {
      const nextEdit = editRef.current, nextName = nameRef.current.trim() || t('나의 테마');
      service.save({ id: 'custom-' + crypto.randomUUID(), name: nextName, ...nextEdit, vars: { ...nextEdit.vars } });
      const next = { edit: nextEdit, name: nextName };
      savedRef.current = next; setSaved(next); setError(''); setFailed(null); colors.clearAll();
    } catch (failure) { setError(saveErrorText(failure)); }
    return null;
  };
  const cancelCreated = () => { syncScope('all', savedRef.current.edit, savedRef.current.name); setError(''); colors.clearAll(); };
  const retry = (): UpdateResult => {
    const failed = failedSaveRef.current;
    if (!failed) return 'ok';
    return persistCustom(failed.scope === 'name' ? savedRef.current.edit : failed.edit,
      failed.scope === 'edit' ? savedRef.current.name : failed.name, failed.scope);
  };
  useThemeFlush({ isCustom, rules, colors, savedRef, nameRef, failedSaveRef, persistCustom, retry });
  const remove = () => service.remove({ ...(current as CustomTheme), name: savedRef.current.name, ...savedRef.current.edit, vars: { ...savedRef.current.edit.vars } });
  return {
    isCustom, saved, edit, name, error, setError, failedSave, colorDrafts: colors.map,
    getColorDraft: colors.get, setColorDraft: colors.set, isReloadBusy: () => reloadBusy.current,
    settleColorDraft, validateColorDraft, update, selectScheme, changeName, commitName, discardPreview,
    saveCreated, cancelCreated, retry, remove,
  };
}

export function ThemeEditor({ current, rules: supplied }: { current: Theme; rules?: ThemeRule[] }) {
  const { parts } = catalog(), root = useRef<HTMLDivElement>(null);
  const rules = useMemo(() => supplied ?? themeRules(), [supplied]);
  const draft = useThemeDraft(current, rules);
  const [notice, setNotice] = useState(''), [picking, setPicking] = useState<Picking>(null), [selection, setSelection] = useState<Selection>(null);
  const ratioMoved = useRef<Partial<Record<RatioKey, boolean>>>({}), activeTokenRef = useRef<string | null>(null);
  const declared = declarations(rules, draft.edit.base, draft.edit.scheme);
  const nameHandlers = useTextCommit(draft.commitName);
  const onActiveToken = useCallback((key: string | null) => { activeTokenRef.current = key; }, []);
  const shouldClosePopover = () => {
    if (draft.isReloadBusy()) return false;
    const key = activeTokenRef.current;
    return key ? draft.validateColorDraft(key) : true;
  };
  const saveCreated = () => {
    const invalidKey = draft.saveCreated();
    if (!invalidKey || activeTokenRef.current === invalidKey) return;
    const owner = tokenOwnerPart(parts, invalidKey, declared);
    if (selection?.part.id !== owner.id) {
      root.current?.querySelector<HTMLElement>(`[data-part="${owner.id}"]`)?.focus({ preventScroll: true });
    }
    setPicking(null);
    setSelection({ part: owner, role: invalidKey });
  };
  const changeSelection = (next: Selection) => {
    if (selection?.role && (!next || next.role !== selection.role || next.part.id !== selection.part.id)) {
      draft.settleColorDraft(activeTokenRef.current ?? selection.role);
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
          <Button variant="primary" onPress={saveCreated}>{t('저장')}</Button></>}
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
        startPick={(kind, target) => { draft.settleColorDraft(activeTokenRef.current ?? target); setSelection(null); setPicking({ kind, target, part, role: target }); }} />} />
  </div>;
}
