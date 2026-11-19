import { memo, useState } from 'react';
import type { RefObject } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { IconButton, SmallLabelButton } from '../../parts/controls';
import { TimeTag } from '../detail/TimeTag';
import { dismissLabel, noticeBody, noticeKind, noticePath } from './model';
import type { InboxRow } from './model';

type Props = {
  row: InboxRow; now: number; busy: boolean; buttons: RefObject<Map<string, HTMLButtonElement>>;
  onDismiss: (row: InboxRow) => void; onRetro: (row: InboxRow) => void; onAction: (row: InboxRow) => void;
};
export const NoticeRow = memo(function NoticeRow({ row, now, busy, buttons, onDismiss, onRetro, onAction }: Props) {
  const [expanded, setExpanded] = useState(false), path = noticePath(row), { full, preview } = noticeBody(row);
  const external = path?.startsWith('http');
  const text = <><span className="inbox-project">{row.projectName}</span><span className="inbox-kind">{noticeKind(row)}</span>
    <strong>{row.label}</strong>{preview && <span className="inbox-preview">{preview}</span>}</>;
  const action = row.kind === 'design_ready' ? t('등록') : row.ask === 'revise' ? t('수정') : t('작성');
  return <li className="inbox-notice">
    <div className="inbox-line">
      {row.kind === 'retro' ? <AriaButton className="inbox-summary" isDisabled={busy} onPress={() => onRetro(row)}>{text}</AriaButton>
        : path ? <a className="inbox-summary" href={path} target={external ? '_blank' : undefined} rel={external ? 'noopener noreferrer' : undefined}>{text}</a>
          : <AriaButton className="inbox-summary" aria-expanded={expanded} onPress={() => setExpanded(!expanded)}>{text}</AriaButton>}
      <TimeTag at={row.at} now={now} />
      {['design_ready', 'design_ask'].includes(row.kind) && <SmallLabelButton isDisabled={busy} onPress={() => onAction(row)}>{action}</SmallLabelButton>}
      <IconButton icon="x" size="small" label={dismissLabel(row)} ref={node => { if (node) buttons.current.set(row.identity, node); else buttons.current.delete(row.identity); }} onPress={() => onDismiss(row)} />
    </div>
    {expanded && <div className="inbox-expanded">{row.label}{full && <p>{full}</p>}</div>}
  </li>;
});
