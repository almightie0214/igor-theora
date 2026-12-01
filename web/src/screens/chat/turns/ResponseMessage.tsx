import type { ReactNode } from 'react';
import { ChatMessage, ChatMessageBubble } from '@astryxdesign/core/Chat';

export function ResponseMessage({ metadata, children }: { metadata: ReactNode; children: ReactNode }) {
  return <ChatMessage sender="assistant" name="Theora" metadata={metadata}>
    <ChatMessageBubble variant="ghost">{children}</ChatMessageBubble>
  </ChatMessage>;
}
