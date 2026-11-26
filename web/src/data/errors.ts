export type ErrorKind = 'conflict' | 'invalid' | 'not-found' | 'server' | 'http' | 'network' | 'json' | 'cancelled';
export type RequestIdentity = { id: number; address: string; path?: string };

export class ApiError extends Error {
  constructor(
    message: string,
    readonly kind: ErrorKind,
    readonly request: RequestIdentity,
    readonly status = 0,
    readonly body: unknown = undefined,
  ) { super(message); this.name = 'ApiError'; }
}

export function statusKind(status: number): ErrorKind {
  switch (status) {
    case 409: return 'conflict';
    case 400: return 'invalid';
    case 404: return 'not-found';
    default: return status >= 500 ? 'server' : 'http';
  }
}

// JSON parser diagnostics can quote private response contents. Keep only a safe position.
export function jsonDiagnostic(error: unknown): string {
  const text = error instanceof Error ? error.message : '';
  const position = text.match(/(?:at position \d+(?: \(line \d+ column \d+\))?|at line \d+ column \d+ of the JSON data)$/)?.[0];
  return 'SyntaxError' + (position ? ' · ' + position : '');
}

export type ErrorNotice = { error: ApiError; key: string };
export type ErrorState = { area: ErrorNotice | null; notices: readonly ErrorNotice[] };

export class ErrorStore {
  private id = 0;
  private address = '';
  private owner = 0;
  private successes = new Map<string | undefined, number>();
  private state: ErrorState = { area: null, notices: [] };
  private listeners = new Set<() => void>();
  getSnapshot = () => this.state;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  begin(path?: string): RequestIdentity { return { id: ++this.id, address: this.address, path }; }
  setAddress(address: string) {
    if (address === this.address) return;
    this.address = address;
    this.owner = this.id;
    this.successes.clear();
    this.publish({ ...this.state, area: null });
  }
  success(request: RequestIdentity) {
    if (request.address !== this.address) return;
    const { path, id } = request;
    this.successes.set(path, Math.max(id, this.successes.get(path) ?? 0));
    const clearArea = this.state.area?.error.request.path === path && id > this.owner;
    const notices = path !== undefined
      ? this.state.notices.filter(item => !(item.error.request.path === path && item.error.request.address === request.address && item.error.request.id < id))
      : this.state.notices;
    if (clearArea || notices.length !== this.state.notices.length) {
      this.publish({ area: clearArea ? null : this.state.area, notices });
    }
  }
  report(error: ApiError, key = '', inline = false) {
    if (error.kind === 'cancelled' || inline) return;
    const notice = { error, key };
    const notices = this.state.notices.filter(item => key ? item.key !== key : item.error.message !== error.message);
    let area = this.state.area;
    const { id, address, path } = error.request;
    if (address === this.address && id > Math.max(this.owner, this.successes.get(path) ?? 0)
      && !['refresh', 'partial', 'quota', 'login'].includes(key)) {
      this.owner = id;
      area = notice;
    }
    this.publish({ area, notices: [...notices, notice] });
  }
  dismiss(notice: ErrorNotice) {
    this.publish({ ...this.state, notices: this.state.notices.filter(item => item !== notice) });
  }
  private publish(state: ErrorState) { this.state = state; this.listeners.forEach(listener => listener()); }
}
