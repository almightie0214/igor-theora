import { t } from '../../app/language';
import { IconButton } from '../../parts/controls';

export function RoleOrder({ name, index, disabled, move }: { name: string; index: number; disabled: boolean; move: (to: number) => void }) {
  return <IconButton label={t('순서 이동')} icon="grip" className="role-order" isDisabled={disabled}
    data-role-order={name} data-index={index}
    aria-description={t(disabled ? '기본 순서에서만 순서를 바꿀 수 있습니다' : '드래그로 순서 변경 · Alt+위/아래')}
    onKeyDown={event => {
      if (!['ArrowUp', 'ArrowDown'].includes(event.key)) return;
      event.preventDefault(); event.stopPropagation(); move(index + (event.key === 'ArrowUp' ? -1 : 1));
    }} />;
}
