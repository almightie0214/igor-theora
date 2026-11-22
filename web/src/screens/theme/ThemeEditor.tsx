import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { Button, IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { ConfirmDialog, SelectionList } from '../../parts/surfaces';
import { catalog, ratios } from './catalog';
import { ColorRange } from './ColorControls';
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

export function ThemeEditor({ current, rules: supplied }: { current: Theme; rules?: ThemeRule[] }) {
  const service = useThemes(), { parts } = catalog(), root = useRef<HTMLDivElement>(null);
  const [edit, setEdit] = useState<ThemeEdit>(() => ({ base: current.base ?? current.id, scheme: current.scheme, vars: { ...current.vars } }));
  const [name, setName] = useState(current.base ? current.name : t('나의 테마')), [error, setError] = useState(''), [notice, setNotice] = useState('');
  const [picking, setPicking] = useState<Picking>(null), [selection, setSelection] = useState<Selection>(null);
  const rules = useMemo(() => supplied ?? themeRules(), [supplied]);
  const declared = declarations(rules, edit.base, edit.scheme);
  const saved = useRef({ edit, name });
  // Preview tracks visible display lifetime; draft protection follows React state across Activity hides.
  const paint = useEffectEvent(() => { service.edit(edit); });
  const restore = useEffectEvent(() => { service.edit(); });
  useEffect(() => { paint(); return () => restore(); }, [edit]);
  useReloadDraft(() => JSON.stringify(saved.current) !== JSON.stringify({ edit, name }));
  const update = (key: string, value: string) => {
    const vars = { ...edit.vars };
    if (value) vars[key] = value; else delete vars[key];
    if (cyclic(declared, vars)) { setError(t('순환')); return false; }
    setEdit({ ...edit, vars }); setError(''); return true;
  };
  const cancelPick = () => {
    const target = picking?.part.id;
    setPicking(null);
    queueMicrotask(() => root.current?.querySelector<HTMLElement>(`[data-part="${target}"]`)?.focus({ preventScroll: true }));
  };
  const chooseSource = (key: string) => {
    if (!picking) return;
    const value = picking.kind === 'link' ? `var(${key})` : sampleColor(key);
    if (value === null) setError(t('색을 읽을 수 없습니다'));
    else update(picking.target, value);
    const { part, role } = picking;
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
  const save = () => {
    try {
      service.save({ id: current.base ? current.id : 'custom-' + crypto.randomUUID(), name: name.trim() || t('나의 테마'), ...edit, vars: { ...edit.vars } });
      saved.current = { edit, name }; setError('');
    } catch (failure) { setError(t('저장하지 못했습니다. 다시 시도하세요.') + ' ' + String(failure)); }
  };
  const copy = async () => {
    try { await navigator.clipboard.writeText(themeCSS(name, edit, rules)); setNotice(t('복사됨')); }
    catch (failure) { setError(String(failure)); }
  };
  return <div ref={root} className="theme-editor" data-reload-clean>
    <div className="theme-edit-heading"><TextInput label={t('이름')} value={name} onChange={setName} />
      <div className="theme-edit-actions"><Button onPress={() => { setEdit(saved.current.edit); setName(saved.current.name); setError(''); }}>{t('취소')}</Button>
        <Button variant="primary" onPress={save}>{t('저장')}</Button>
        <SmallLabelButton onPress={() => { void copy(); }}>{t('CSS로 복사')}</SmallLabelButton>
        {current.base && <ConfirmDialog trigger={<IconButton label={t('삭제')} icon="trash" variant="danger" />}
          title={t('정말 삭제')} description={current.name} confirmLabel={t('삭제')} onConfirm={() => service.remove(current as CustomTheme)} />}
      </div>
    </div><SelectionList label={t('상태색·그림자 기본값')} selectedKey={edit.scheme}
      items={[{ id: 'light', label: t('라이트') }, { id: 'dark', label: t('다크') }]} onSelectionChange={key => {
        const scheme = key as Scheme;
        if (cyclic(declarations(rules, edit.base, scheme), edit.vars)) setError(t('순환'));
        else { setEdit({ ...edit, scheme }); setError(''); }
      }} />
    {error && <p className="theme-error" role="alert">{error}</p>}{notice && <p role="status">{notice}</p>}
    <div className="theme-ratios">{ratios().map(([key, label]) => <ColorRange key={key} label={label}
      value={ratioAmount(key as RatioKey, edit, declared)} onChange={value => update('--mix-' + key, value + '%')} />)}</div>
    <h3>{t('샘플')}</h3>{picking && <p role="status">{picking.kind === 'import' ? t('가져올 부분을 누르세요 · Esc 취소') : t('연결할 부분을 누르세요 · Esc 취소')}</p>}
    <ThemeSample parts={parts} selection={selection} setSelection={setSelection} picking={picking} chooseSource={chooseSource} valueText={key => valueText(key, edit, parts)}
      palette={(key, part, back) => <Palette key={key} token={key} part={part} edit={edit} declared={declared} rules={rules} update={update} back={back}
        startPick={(kind, target) => { setSelection(null); setPicking({ kind, target, part, role: target }); }} />} />
  </div>;
}
