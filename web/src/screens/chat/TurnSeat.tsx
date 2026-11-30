import type { ReactNode } from 'react';
import { LiveResponse, useDesignStream } from './LiveResponse';
import type { TranscriptOptions } from './turns/types';
import { Progress } from './Progress';
import type { StreamIdentity, Turn } from './types';
import { pendingTurn } from './types';

export type TurnSlots = { progress: ReactNode; response: ReactNode };
export type RenderTurn = (turn: Turn, slots: TurnSlots) => ReactNode;
type Props = {
  turn: Turn; project: string; active: boolean; chat?: number; live: boolean;
  profile?: TranscriptOptions['profile']; applied?: boolean; onApplied?: () => void; renderTurn: RenderTurn;
};
function RunSeat({ turn, active, live, profile, applied, onApplied, identity, renderTurn }: Props & { identity: StreamIdentity }) {
  const { state, stream } = useDesignStream(identity, active && live);
  const commentary = state.items.filter(item => item.kind === 'commentary').at(-1)?.text;
  return renderTurn(turn, {
    progress: <Progress key={turn.run_id} turn={turn} project={identity.project} active={active} commentary={commentary}
      applied={applied} onApplied={onApplied} />,
    response: live ? <LiveResponse profile={profile} identity={identity} active={active} state={state} stream={stream} /> : null,
  });
}
/** The turn renderer places approvals after progress and before response; saved answer
 * and decision cards follow it. It owns transcript semantics, not this transport seat. */
export function TurnSeat(props: Props) {
  const { turn, project, chat, active, applied, onApplied, renderTurn } = props;
  if (chat && turn.run_id) return <RunSeat {...props} identity={{ project, chat, turn: turn.id, run: turn.run_id }} />;
  return renderTurn(turn, { progress: pendingTurn(turn) || turn.run_id
    ? <Progress key={turn.run_id} turn={turn} project={project} active={active} applied={applied} onApplied={onApplied} /> : null, response: null });
}
