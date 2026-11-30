export function focusReady(node: HTMLElement | null | undefined): node is HTMLElement {
  return Boolean(node?.isConnected && !node.closest('[hidden],[inert]') && !node.matches(':disabled')
    && node.checkVisibility({ visibilityProperty: true }));
}
export function focusVisible(node: HTMLElement | null | undefined) {
  if (!focusReady(node)) return false;
  node.focus({ preventScroll: true });
  return document.activeElement === node;
}
function focusableHeading(heading: HTMLElement | null): HTMLElement | null {
  if (heading && !heading.hasAttribute('tabindex')) heading.tabIndex = -1;
  return heading;
}
export function visibleHeading(root: HTMLElement): HTMLElement | null {
  // Hidden Activity branches keep their headings in the DOM; return focus only to one the user can see.
  return focusableHeading([...root.querySelectorAll<HTMLElement>('h1,h2')].find(focusReady) ?? null);
}
export function screenHeading(root: HTMLElement): HTMLElement | null {
  const header = root.querySelector<HTMLElement>('.shell-header');
  const stage = root.querySelector<HTMLElement>('.shell-stage') ?? root;
  const custom = [...(header?.querySelectorAll<HTMLElement>('.header-bar-custom [role="heading"]') ?? [])].find(focusReady);
  if (custom) return focusableHeading(custom);
  const stageH1 = [...stage.querySelectorAll<HTMLElement>('h1')].find(focusReady);
  if (stageH1) return focusableHeading(stageH1);
  const headerHeading = [...(header?.querySelectorAll<HTMLElement>('[role="heading"]') ?? [])].find(focusReady);
  if (headerHeading) return focusableHeading(headerHeading);
  return visibleHeading(stage);
}
export function activePanelTitle(root: Element | null | undefined): HTMLElement | null {
  return [...root?.querySelectorAll<HTMLElement>('[data-layout-focus="panel-title"]') ?? []].find(focusReady) ?? null;
}

type Position = { node: HTMLElement; top: number; left: number };
type Memory = {
  node: HTMLElement; scope: string; table?: HTMLElement; label?: string;
  row?: string; href?: string;
};

/** One screen owns one return attempt. Tables only supply their actual publication
 * state; no DOM mutation or elapsed-time heuristic can complete a collection. */
export class ScreenReturn {
  private saved: Memory | null = null;
  private positions: Position[] = [];
  private tables = new Map<HTMLElement, boolean>();
  private root: HTMLElement | null = null;
  private pending = false;
  private reconnecting = false;
  private fellBackToRoot = false;
  private visibility: MutationObserver | null = null;

  remember(node: HTMLElement, scope: string) {
    // Portals bubble through React owners, but are not openers inside this screen.
    const root = this.root ?? node.closest<HTMLElement>('.shell-screen');
    if (this.pending || !root?.contains(node) || this.isGridParking(node)) return;
    this.root = root;
    const table = node.closest<HTMLElement>('.table-scroll') ?? undefined;
    this.saved = { node, scope, table, label: table?.getAttribute('aria-label') ?? undefined,
      row: node.closest<HTMLElement>('tr[data-key]')?.dataset.key,
      href: node.closest('a[href]')?.getAttribute('href') ?? undefined };
  }
  leave(root: HTMLElement) {
    this.cancel();
    this.reconnecting = true;
    this.positions = [root, ...root.querySelectorAll<HTMLElement>('*')]
      .filter(node => !node.closest('.shell-panel-list[inert]')
        && node.checkVisibility({ visibilityProperty: true })
        && (node.scrollTop !== 0 || node.scrollLeft !== 0))
      .map(node => ({ node, top: node.scrollTop, left: node.scrollLeft }));
  }
  start(root: HTMLElement, scope: string, skipFocus = false) {
    const reconnecting = this.reconnecting;
    this.cancel(); this.root = root; this.reconnecting = reconnecting;
    if (this.saved && this.saved.scope !== scope) { this.saved = null; this.positions = []; }
    if (skipFocus) { this.reconnecting = false; return; }
    // A child layout owner may already have handed focus to a valid destination.
    const active = document.activeElement;
    if (active instanceof HTMLElement && active !== document.body && active !== this.saved?.node
      && focusReady(active) && !this.isGridParking(active)) { this.reconnecting = false; return; }
    this.pending = true;
    document.addEventListener('pointerdown', this.cancel, true);
    document.addEventListener('keydown', this.cancel, true);
    document.addEventListener('focusin', this.moved, true);
    this.visibility = new MutationObserver(() => { if (!focusReady(root)) this.cancel(); });
    for (let node: HTMLElement | null = root; node; node = node.parentElement) {
      this.visibility.observe(node, { attributes: true, attributeFilter: ['hidden', 'inert', 'style', 'class'] });
    }
    this.restore();
  }
  publish = (scroll: HTMLElement, ready: boolean | null) => {
    if (ready === null) this.tables.delete(scroll); else this.tables.set(scroll, ready);
    if (ready !== null) this.restore();
  };
  cancel = () => {
    this.pending = false;
    this.reconnecting = false;
    this.fellBackToRoot = false;
    this.visibility?.disconnect(); this.visibility = null;
    document.removeEventListener('pointerdown', this.cancel, true);
    document.removeEventListener('keydown', this.cancel, true);
    document.removeEventListener('focusin', this.moved, true);
  };
  promoteHeading = () => {
    const root = this.root;
    if (!root || !this.fellBackToRoot) return;
    this.fellBackToRoot = false;
    if (!focusReady(root)) return;
    if (document.activeElement !== root && document.activeElement !== document.body) return;
    focusVisible(visibleHeading(root));
  };
  private moved = (event: FocusEvent) => {
    if (event.target instanceof HTMLElement && event.target !== document.body
      && focusReady(event.target) && !this.isGridParking(event.target)) this.cancel();
  };
  private restore() {
    const root = this.root;
    if (!this.pending || !root) return;
    if (!focusReady(root)) { this.cancel(); return; }
    const coveredTitle = [...root.querySelectorAll('.shell-panel-list[inert]')]
      .map(list => activePanelTitle(list.parentElement?.querySelector(':scope > .shell-panel-detail')))
      .find(focusReady);
    if (coveredTitle) { this.finish(coveredTitle); return; }
    const saved = this.saved;
    if (saved?.table) { this.restoreTable(root, saved); return; }
    const sameLink = saved?.href && [...root.querySelectorAll<HTMLAnchorElement>('a[href]')]
      .find(node => node.getAttribute('href') === saved.href && focusReady(node));
    this.finish(focusReady(saved?.node) ? saved.node : sameLink || visibleHeading(root) || root);
  }
  private returnTable(root: HTMLElement, saved: Memory) {
    return [...root.querySelectorAll<HTMLElement>('.table-scroll')]
      .find(node => node === saved.table || node.getAttribute('aria-label') === saved.label);
  }
  private isGridParking(node: HTMLElement) {
    if (!(this.pending || this.reconnecting) || !this.root || !this.saved?.table) return false;
    const table = this.returnTable(this.root, this.saved);
    return Boolean(table && table.querySelector('[role=grid]') === node);
  }
  private restoreTable(root: HTMLElement, saved: Memory) {
    const table = this.returnTable(root, saved);
    if (!table || !this.tables.get(table)) return;
    const row = [...table.querySelectorAll<HTMLElement>('tr[data-key]')]
      .find(node => node.dataset.key === saved.row && focusReady(node));
    this.finish(focusReady(saved.node) && table.contains(saved.node) ? saved.node : row ?? table);
  }
  private positionsPublished() {
    // The vertical scroll owner can contain the table rather than be the table.
    // Inert/visibility-hidden covering panels still keep their list's collection;
    // display-hidden Activity branches do not participate in this publication.
    return this.positions.every(({ node }) => [node, ...node.querySelectorAll<HTMLElement>('.table-scroll')]
      .filter(table => table.matches('.table-scroll') && table.isConnected && table.checkVisibility())
      .every(table => this.tables.get(table)));
  }
  private finish(node: HTMLElement | null) {
    if (!focusReady(node) || !this.positionsPublished()) return;
    // Positions and focus share one completion boundary, after current rows exist.
    // Remove observers and listeners before our own focus event. Success has no hold.
    const fellBack = node === this.root && !this.saved;
    this.cancel();
    this.positions.forEach(({ node, top, left }) => { node.scrollTop = top; node.scrollLeft = left; });
    if (document.activeElement !== node) focusVisible(node);
    this.fellBackToRoot = fellBack && document.activeElement === this.root;
  }
}
