import type { ReactNode } from 'react';
import { Avatar } from '@astryxdesign/core/Avatar';
import { ChatMessage, ChatMessageBubble } from '@astryxdesign/core/Chat';
import type { TranscriptOptions } from './types';

export function ResponseMessage({ profile, metadata, children }: {
  profile?: TranscriptOptions['profile']; metadata: ReactNode; children: ReactNode;
}) {
  const name = profile?.name?.trim() || 'Theora';
  const src = profile?.avatar ? `/api/assistant/avatar?v=${encodeURIComponent(profile.avatar)}` : undefined;
  return <ChatMessage sender="assistant" name={name} avatar={<Avatar size="sm" tooltip={false} src={src} alt={name} name={Array.from(name)[0]} />}
    metadata={metadata}>
    <ChatMessageBubble variant="ghost">{children}</ChatMessageBubble>
  </ChatMessage>;
}
