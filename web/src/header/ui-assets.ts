import type { ReloadOutcome } from './leave';

export type AssetVersion = { page?: string; style?: string };
export type AssetAction = 'none' | 'reload' | 'style';

export function nextAssetAction(previous: AssetVersion, next: AssetVersion): AssetAction {
  if (previous.page !== undefined && next.page !== undefined && previous.page !== next.page) return 'reload';
  if (previous.style !== undefined && next.style !== undefined && previous.style !== next.style) return 'style';
  return 'none';
}

export function refreshStylesheets(style: string, doc: Document = document): Promise<boolean> {
  const origin = doc.defaultView?.location?.origin || window.location.origin;
  const links = [...doc.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"][href]')].filter(link => {
    try { return new URL(link.getAttribute('href') ?? '', doc.baseURI || origin).origin === origin; }
    catch { return false; }
  });
  if (!links.length) return Promise.resolve(true);
  const results = links.map(old => new Promise<boolean>(resolve => {
    const parent = old.parentElement;
    if (!parent) { resolve(false); return; }
    const next = old.cloneNode(false) as HTMLLinkElement;
    const url = new URL(old.getAttribute('href') ?? '', doc.baseURI || origin);
    url.searchParams.set('v', style);
    next.setAttribute('href', url.pathname + url.search);
    parent.insertBefore(next, old.nextElementSibling);
    next.addEventListener('load', () => { old.remove(); resolve(true); }, { once: true });
    next.addEventListener('error', () => { next.remove(); resolve(false); }, { once: true });
  }));
  return Promise.all(results).then(list => list.every(Boolean));
}

export class UiAssetTracker {
  private baseline: AssetVersion = {};
  private settledPage?: string;
  private failedPage?: string;
  private failedStyle?: string;
  private inFlightPage?: string;
  private inFlightStyle?: string;

  constructor(initial: AssetVersion = {}) {
    this.baseline = { ...initial };
  }

  allowRetry() {
    this.failedPage = undefined;
    this.failedStyle = undefined;
  }

  hasBaselinePage(): boolean {
    return this.baseline.page !== undefined;
  }

  hasPageChanged(page: string | undefined): boolean {
    return this.baseline.page !== undefined && page !== undefined && this.baseline.page !== page;
  }

  observe(
    next: AssetVersion,
    hidden: boolean,
    requestReload: () => Promise<ReloadOutcome>,
    swapStyle: (style: string) => Promise<boolean> = refreshStylesheets,
    onDone?: () => void,
  ) {
    if (this.baseline.page === undefined && next.page !== undefined) this.baseline.page = next.page;
    if (this.baseline.style === undefined && next.style !== undefined) this.baseline.style = next.style;
    const action = nextAssetAction(this.baseline, next);
    if (action === 'reload' && next.page) {
      this.tryReload(next.page, hidden, requestReload, onDone);
      return;
    }
    if (action === 'style' && next.style) this.tryStyle(next.style, hidden, swapStyle, onDone);
  }

  private tryReload(page: string, hidden: boolean, requestReload: () => Promise<ReloadOutcome>, onDone?: () => void) {
    if (hidden || this.settledPage === page || this.failedPage === page || this.inFlightPage !== undefined) return;
    this.inFlightPage = page;
    void requestReload().then(outcome => {
      if (outcome === 'reloaded' || outcome === 'declined') this.settledPage = page;
      else if (outcome === 'failed') this.failedPage = page;
    }).finally(() => {
      if (this.inFlightPage === page) this.inFlightPage = undefined;
      onDone?.();
    });
  }

  private tryStyle(style: string, hidden: boolean, swapStyle: (style: string) => Promise<boolean>, onDone?: () => void) {
    if (hidden || this.failedStyle === style || this.inFlightStyle !== undefined) return;
    this.inFlightStyle = style;
    void swapStyle(style).then(ok => {
      if (ok) this.baseline.style = style;
      else this.failedStyle = style;
    }).finally(() => {
      if (this.inFlightStyle === style) this.inFlightStyle = undefined;
      onDone?.();
    });
  }
}
