export type PhotoBytes = Blob | ArrayBuffer | Uint8Array;

export type PhotoItem = {
  id?: string;
  name: string;
  mime: string;
  read: (signal?: AbortSignal) => PhotoBytes | Promise<PhotoBytes>;
};

export type PhotoScope = {
  source: string;
  chatId: number;
};

export type PhotoOpenRequest = {
  items: readonly PhotoItem[];
  index: number;
  scope?: PhotoScope;
  trigger?: HTMLElement | null;
  resolveTrigger?: () => HTMLElement | null;
};

export type PhotoViewerApi = {
  isOpen: boolean;
  open: (request: PhotoOpenRequest) => void;
  close: (restoreFocus?: boolean) => void;
  syncScope: (scope: PhotoScope) => void;
  adoptScope: (from: PhotoScope, to: PhotoScope, resolveTrigger?: () => HTMLElement | null) => void;
};
