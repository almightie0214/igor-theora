import { ApiError, jsonDiagnostic } from './errors';
import type { ConsoleStore } from './store';
import type { BaseMessage, LogMessage, RowsMessage, TablesMessage } from './types';

export type EventStream = Pick<EventTarget, 'addEventListener'> & { close(): void };
export type EventFactory = (path: string) => EventStream;
export type Visibility = Pick<Document, 'hidden' | 'addEventListener' | 'removeEventListener'>;
type Connection = { stream: EventStream; active: boolean; projects: string[]; primary?: boolean };

/** EventSource owns network retries. No polling or application timers are needed.
 * The current server accepts only project=; every reconnection supplies a fresh base.
 */
export class ConsoleEvents {
  private running = false;
  private primary?: Connection;
  private foreign?: Connection;
  private sources: string[] = [];
  constructor(
    private store: ConsoleStore,
    private create: EventFactory = path => new EventSource(path),
    private visibility: Visibility = document,
  ) {}
  start = () => {
    if (this.running) throw new Error('Console events already started');
    this.running = true;
    this.visibility.addEventListener('visibilitychange', this.sync);
    this.sync();
    return () => {
      this.running = false;
      this.visibility.removeEventListener('visibilitychange', this.sync);
      this.sync();
    };
  };
  /** Readable registered sources plus any explicitly opened foreign source. */
  setSources(projects: readonly string[]) {
    this.sources = [...new Set(projects)].sort();
    this.syncForeign();
  }
  private sync = () => {
    const visible = this.running && !this.visibility.hidden;
    this.store.setVisible(visible);
    if (!visible) {
      this.close(this.primary); this.primary = undefined;
      this.close(this.foreign); this.foreign = undefined;
      return;
    }
    this.primary ??= this.open('/events', [], true);
    this.syncForeign();
  };
  private syncForeign() {
    const current = this.store.getSnapshot().currentProject;
    if (!this.running || this.visibility.hidden || !current) return;
    const ids = this.sources.filter(id => id !== current);
    if (JSON.stringify(ids) === JSON.stringify(this.foreign?.projects ?? [])) return;
    this.close(this.foreign); this.foreign = undefined;
    if (ids.length) this.foreign = this.open('/events?project=' + encodeURIComponent(ids.join(',')), ids);
  }
  private close(connection?: Connection) {
    if (!connection) return;
    connection.active = false;
    connection.stream.close();
    this.store.logs.disconnect(connection.projects);
  }
  private open(path: string, projects: string[] = [], primary = false): Connection {
    const connection: Connection = { stream: this.create(path), active: true, projects, primary };
    const apply = (name: string, receive: (data: string) => void) => {
      connection.stream.addEventListener(name, event => {
        if (!connection.active || this.visibility.hidden || !(event instanceof MessageEvent)) return;
        try { receive(String(event.data)); }
        catch (error) {
          const errors = this.store.api.errors;
          errors.report(new ApiError(`JSON · SSE /events ${name} · ${jsonDiagnostic(error)}`, 'json', errors.begin()));
        }
      });
    };
    apply('base', data => {
      const message = JSON.parse(data) as BaseMessage;
      connection.projects = message.sources.map(source => source.project);
      this.store.base(message);
      this.syncForeign();
    });
    apply('rows', data => this.store.rows(JSON.parse(data) as RowsMessage));
    apply('log', data => this.store.log(JSON.parse(data) as LogMessage));
    apply('tables', data => this.store.tables(JSON.parse(data) as TablesMessage));
    apply('ui', () => this.store.uiRestart());
    connection.stream.addEventListener('error', () => {
      if (!connection.active || this.visibility.hidden) return;
      this.store.logs.disconnect(connection.projects);
      this.store.streamError(connection.projects, connection.primary);
    });
    return connection;
  }
}
