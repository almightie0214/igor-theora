export type ImagePreview = { canvas: HTMLCanvasElement; width: number; height: number };
export type DraftFile = {
  id: string;
  name: string;
  mime: string;
  bytes: Uint8Array;
  data: string;
  preview: ImagePreview | null;
};
export type ChatAttachment = { id: number; name: string; mime: string; size: number };
export type ChatTurn = {
  id: number;
  kind?: string;
  text?: string;
  answer?: string;
  /** What the designer wrote on the way, before the answer; shown dimmed and left out of copy. */
  said?: readonly string[];
  error?: string;
  delivery?: string;
  edit_version?: number;
  attachments?: readonly ChatAttachment[];
};
export type CopyKind = 'user' | 'answer' | 'local' | 'stream';
export type QueueAction = 'toggle' | 'edit' | 'cancel';
export type QueueChat = { queue_paused?: boolean; pending_choice?: number; registering_turn_id?: number };
