import { t } from '../../app/language';
import type { Target } from './navigation';
import type { ChatSummary } from './types';

/** web-chat seat contract: target includes the effective source, not the list filter.
 * A goal + matching chat uses that chat; a goal without chat is read-only until first
 * POST /design/send {goal, text, request_id}. A new target sends neither goal nor chat.
 * All sends use ?project=target.project. Existing /design/<id>?source= URLs retain
 * their explicit source. Merely rendering this seat never creates a conversation. */
export function ChatPane({ target, chat, attention }: { target?: Target; chat?: ChatSummary; attention: boolean }) {
  return <section className="workspace-pane" aria-label={t('Goal 대화')}>
    <header className="workspace-pane-head"><h2 data-user>{chat?.title || t('Goal 대화')}</h2>
      {attention && <span role="status">{t('답이 필요함')}</span>}</header>
    <div className="workspace-pane-body">
      {!target && <p>{t('대화를 선택하거나 새 Goal 대화를 시작하세요.')}</p>}
      {target?.kind === 'goal' && !chat && <p>{t('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.')}</p>}
      {chat?.preview && <p data-user>{chat.preview}</p>}
    </div>
  </section>;
}
