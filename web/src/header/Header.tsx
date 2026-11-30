import { t } from '../app/language';
import { useAddress } from '../app/navigation';
import type { Address } from '../app/address';
import { HeaderBarSlot, HeaderToolSlot, useHeaderBarClaimed } from './HeaderTools';

function title(address: Address) {
  if (address.path === '/' && !address.query.has('view') || address.path?.startsWith('/goal/') || address.taskId && !address.list) return 'Goal';
  // Task 화면의 탭·수·검색·도구는 본문 위 목록 줄(HeaderListBar)에 있다.
  if (address.list) return 'Task';
  if (address.path === '/inbox') return t('받은편지함');
  const titles: Record<string, string> = {
    design: t('대화'), compare: t('비교'), usage: t('사용량'), settings: t('설정'), projects: t('프로젝트'),
  };
  return titles[address.legacyScreen ?? ''] ?? t('로컬 콘솔');
}

export function Header() {
  const address = useAddress();
  const customBar = useHeaderBarClaimed();
  return (
    <div className="header-bar" data-reload-clean>
      <HeaderBarSlot />
      {!customBar && <span className="header-title" role="heading" aria-level={1}>{title(address)}</span>}
      {!address.list && <HeaderToolSlot name="create" />}
      {!address.list && <HeaderToolSlot name="tools" />}
    </div>
  );
}
