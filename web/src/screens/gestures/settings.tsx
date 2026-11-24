import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { Button, Icon, IconButton, IconToggle, SmallLabelButton } from '../../parts/controls';
import { ModalDialog } from '../../parts/surfaces';
import type { SettingsSection } from '../settings/contract';
import type { Binding } from './recognition';
import { gestureArrows } from './recognition';
import { useGestures } from './GestureServices';
import { GestureEditor } from './GestureEditor';
import { GestureShape } from './GestureShape';
import { actionNames } from './labels';

export function GestureSettings() {
  const { preferences } = useGestures();
  const snapshot = useSyncExternalStore(preferences.subscribe, preferences.getSnapshot);
  const value = preferences.read();
  const [editor, setEditor] = useState<{ binding?: Binding; remove?: boolean } | null>(null);
  const add = useRef<HTMLButtonElement>(null), opener = useRef<Element | null>(null), restore = useRef(false);
  useEffect(() => {
    const dismiss = () => { restore.current = false; setEditor(null); };
    window.addEventListener('theora:navigate', dismiss); window.addEventListener('popstate', dismiss);
    return () => { window.removeEventListener('theora:navigate', dismiss); window.removeEventListener('popstate', dismiss); };
  }, []);
  useEffect(() => {
    if (editor || !restore.current) return;
    restore.current = false;
    if (!opener.current?.isConnected) add.current?.focus();
  }, [editor]);
  const open = (binding?: Binding, remove = false) => { opener.current = document.activeElement; setEditor({ binding, remove }); };
  const close = () => { restore.current = true; setEditor(null); };
  return <section className="settings-section gesture-settings">
    <div className="settings-section-head"><h2>{t('마우스 제스처')}</h2>
      <IconToggle label={t('마우스 제스처')} icon="power" isSelected={value.enabled}
        onChange={enabled => preferences.apply({ ...preferences.read(), enabled })} />
    </div>
    {snapshot.pending && <span role="status" aria-label={t('저장 중')} title={t('저장 중')} className="settings-saving"><Icon name="spinner" className="control-spin" /></span>}
    <p>{t('이 환경에만 적용됩니다. 앱과 브라우저는 따로 기억합니다.')}</p>
    <p>{t('입력칸·선택한 글·링크·이미지는 기본 메뉴를 사용합니다. 브라우저 제스처와 충돌하면 끄세요.')}</p>
    {snapshot.readError && <p role="alert">{t('제스처 설정을 읽지 못해 기본값을 사용합니다.')}</p>}
    {snapshot.error && <p role="alert">{t('현재 화면에만 적용됨. 저장하지 못했습니다.')}
      <SmallLabelButton onPress={preferences.save}>{t('다시 시도')}</SmallLabelButton></p>}
    <div className="settings-section-head"><h3>{t('조합')}</h3><IconButton ref={add} label={t('매핑 추가')} icon="plus" onPress={() => open()} /></div>
    <div className="gesture-list-scroll"><table className="gesture-table"><thead><tr>
      {[t('모양'), t('방향 조합'), t('기능'), t('동작')].map(label => <th key={label}>{label}</th>)}
    </tr></thead><tbody>{value.bindings.map(binding => <tr key={binding.sequence}>
      <td><GestureShape sequence={binding.sequence} /></td><td><code>{gestureArrows(binding.sequence)}</code></td><td>{actionNames()[binding.action]}</td>
      <td><div className="gesture-row-actions"><IconButton label={t('매핑 편집') + ' ' + gestureArrows(binding.sequence)} size="small" icon="pencil" onPress={() => open(binding)} />
        <IconButton label={t('삭제') + ' ' + gestureArrows(binding.sequence)} size="small" icon="trash" variant="danger" onPress={() => open(binding, true)} /></div></td>
    </tr>)}</tbody></table></div>
    {!value.bindings.length && <p>{t('등록된 조합이 없습니다.')}</p>}
    {editor && (editor.remove ? <ModalDialog isOpen title={t('삭제')}
      description={t('{0} 매핑을 삭제할까요?', gestureArrows(editor.binding!.sequence))} onOpenChange={open => { if (!open) close(); }}
      footer={<><Button autoFocus onPress={close}>{t('취소')}</Button><Button variant="dangerConfirm" onPress={() => {
        const current = preferences.read();
        preferences.apply({ ...current, bindings: current.bindings.filter(item => item.sequence !== editor.binding!.sequence) }); close();
      }}>{t('삭제')}</Button></>}>{null}</ModalDialog> : <GestureEditor binding={editor.binding} close={close} />)}
  </section>;
}
export default { id: 'gestures', tab: 'gestures', order: 10, needsServerSettings: false, Component: GestureSettings } satisfies SettingsSection;
