import { useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useReloadDraft } from '../../header/ReloadBoundary';
import { Button, SmallLabelButton } from '../../parts/controls';
import { ModalDialog } from '../../parts/surfaces';
import type { Binding, Stroke } from './recognition';
import { actions, gestureArrows, normalizeSequence } from './recognition';
import { actionNames, directionNames } from './labels';
import { useGestures } from './GestureServices';
import { GestureShape } from './GestureShape';
import { ActionSelect } from './ActionSelect';

export function GestureEditor({ binding, close }: { binding?: Binding; close: () => void }) {
  const { preferences, record, cancel } = useGestures();
  const initialSequence = binding?.sequence ?? '', initialAction = binding?.action ?? '';
  const [sequence, setSequence] = useState(initialSequence), [action, setAction] = useState(initialAction);
  const [progress, setProgress] = useState<Stroke | null>(null), [error, setError] = useState('');
  const target = useRef<HTMLDivElement>(null), actionButton = useRef<HTMLButtonElement>(null);
  useReloadDraft(() => sequence !== initialSequence || action !== initialAction || progress !== null);
  useEffect(() => {
    if (!target.current) return;
    const area = target.current;
    area.focus();
    return record({ target: area, progress: value => {
      const rect = area.getBoundingClientRect();
      setProgress(value ? { ...value, points: value.points.map(point => ({ x: point.x - rect.left, y: point.y - rect.top })) } : null);
    }, complete: value => { setSequence(value); setProgress(null); setError(''); } });
  }, [record]);
  const change = (value: string) => { cancel(); setSequence(value); setError(''); };
  const confirm = () => {
    const current = preferences.read();
    let normalized: string;
    try { normalized = normalizeSequence(sequence); }
    catch { setError(t('방향 조합과 제공 동작을 확인하세요.')); target.current?.focus(); return; }
    const duplicate = current.bindings.find(item => item.sequence !== binding?.sequence && item.sequence === normalized);
    if (duplicate) { setError(t('같은 방향 조합이 이미 {0}에 연결되어 있습니다.', actionNames()[duplicate.action])); target.current?.focus(); return; }
    if (!actions.includes(action as Binding['action'])) { setError(t('기능을 선택하세요.')); actionButton.current?.focus(); return; }
    const next: Binding = { sequence: normalized, action: action as Binding['action'] };
    const index = current.bindings.findIndex(item => item.sequence === binding?.sequence);
    if (index < 0) current.bindings.push(next); else current.bindings[index] = next;
    preferences.apply(current); close();
  };
  const shown = progress?.sequence ?? sequence;
  return <ModalDialog isOpen onOpenChange={open => { if (!open) close(); }} title={binding ? t('매핑 편집') : t('매핑 추가')}
    footer={<><Button onPress={close}>{t('취소')}</Button><Button variant="primary" onPress={confirm}>{t('확정')}</Button></>}>
    <form className="gesture-form" onSubmit={event => { event.preventDefault(); confirm(); }}>
      <span id="gesture-record-label">{t('제스처 그리기')}</span>
      <div ref={target} tabIndex={0} role="group" aria-labelledby="gesture-record-label" aria-describedby="gesture-record-hint gesture-error"
        aria-invalid={!!error && error !== t('기능을 선택하세요.')} className="gesture-recording">
        <svg aria-hidden="true">
          <polyline points={progress?.points.map(point => `${point.x},${point.y}`).join(' ') ?? ''} />
        </svg>
      </div>
      <p id="gesture-record-hint">{t('이 영역에서 오른쪽 마우스를 누른 채 그리세요.')}</p>
      <label>{t('방향 조합')}</label><div className="gesture-result"><GestureShape sequence={shown} />
        <output aria-label={t('방향 조합')} aria-live="polite">{shown ? gestureArrows(shown) : t('제스처를 그리거나 방향 버튼을 누르세요.')}</output></div>
      <div className="gesture-directions">{Object.entries(directionNames()).map(([direction, label]) =>
        <SmallLabelButton key={direction} aria-label={label} onPress={() => change(normalizeSequence(sequence + direction))}>{gestureArrows(direction)}</SmallLabelButton>)}
        <SmallLabelButton onPress={() => change(sequence.slice(0, -1))}>{t('마지막 방향 지우기')}</SmallLabelButton>
        <SmallLabelButton onPress={() => change('')}>{t('다시 그리기')}</SmallLabelButton></div>
      <ActionSelect value={action} error={error === t('기능을 선택하세요.')} button={actionButton}
        onChange={value => { setAction(value); setError(''); }} />
      {error && <p role="alert" id="gesture-error">{error}</p>}
    </form>
  </ModalDialog>;
}
