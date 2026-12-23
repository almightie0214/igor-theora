import { useEffect, useRef, useState } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { Popover } from '@astryxdesign/core/Popover';
import { Switch } from '@astryxdesign/core/Switch';
import { endReason, errorText, request, taskPath, type Decision } from './api';
import { dayLabel } from './detail';
import { CopyButton, Icon, IconButton } from './icons';
import { send, useDesktop } from './Desktop';
import './inbox.css';
import { locale, say } from './text'

const categories = {
  all: { label: say('전체'), dot: '' },
  intervention: { label: say('개입'), dot: 'warn' },
  landing: { label: say('착륙'), dot: 'ok' },
  stop: { label: say('멈춤#상태'), dot: 'err' },
  error: {label:say('앱 오류'),dot:'err'},
  unread: { label: say('안 읽음'), dot: '' },
} as const;
type Filter = keyof typeof categories;
type InboxNotice = Decision & { kind: Exclude<Decision['kind'], 'decision'> };
const filters = Object.keys(categories) as Filter[];
const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

function pushSupport() {
  if (!('Notification' in window) || !('serviceWorker' in navigator) || !('PushManager' in window)) {
    return say('이 브라우저는 시스템 알림을 지원하지 않습니다.');
  }
  if (Notification.permission === 'denied') return say('알림 권한이 거부되었습니다.');
  return '';
}

function PushSettings() {
  const [open, setOpen] = useState(false);
  const [enabled, setEnabled] = useState(false);
  const [checking, setChecking] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const unavailable = pushSupport();

  useEffect(() => {
    if (!open || unavailable) return;
    let current = true;
    setChecking(true);
    (async () => {
      const registration = await navigator.serviceWorker.getRegistration('/');
      const subscription = await registration?.pushManager.getSubscription();
      if (current) setEnabled(!!subscription);
    })().catch(cause => { if (current) setError(errorText(cause)); })
      .finally(() => { if (current) setChecking(false); });
    return () => { current = false; };
  }, [open, unavailable]);

  async function change(on: boolean) {
    setSaving(true);
    setError('');
    try {
      if (on) {
        const permission = await Notification.requestPermission();
        if (permission !== 'granted') {
          if (permission === 'default') setError(say('알림 권한을 허용하지 않았습니다.'));
          return;
        }
        await navigator.serviceWorker.register('/sw.js');
        const registration = await navigator.serviceWorker.ready;
        const { public_key } = await request<{ public_key: string }>('/api/push/key');
        const bytes = atob(public_key.replace(/-/g, '+').replace(/_/g, '/'));
        const existing = await registration.pushManager.getSubscription();
        const subscription = existing ?? await registration.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: Uint8Array.from(bytes, letter => letter.charCodeAt(0)),
        });
        try {
          await request('/api/push/subscribe', { endpoint: subscription.endpoint });
        } catch (cause) {
          if (!existing) await subscription.unsubscribe();
          throw cause;
        }
      } else {
        const registration = await navigator.serviceWorker.getRegistration('/');
        const subscription = await registration?.pushManager.getSubscription();
        if (subscription) {
          await request('/api/push/unsubscribe', { endpoint: subscription.endpoint });
          try {
            await subscription.unsubscribe();
          } catch (cause) {
            if (await registration?.pushManager.getSubscription()) {
              await request('/api/push/subscribe', { endpoint: subscription.endpoint });
            }
            throw cause;
          }
        }
      }
      setEnabled(on);
    } catch (cause) {
      setError(errorText(cause));
    } finally {
      setSaving(false);
    }
  }

  return <Popover label={say('알림 설정')} closeButtonLabel={say('알림 설정 닫기')} alignment="end"
    padding={3} isOpen={open} onOpenChange={setOpen} content={
      <div className="notice-settings">
        <Switch label={say('착륙·멈춤·허락 기다림 시스템 알림')} labelPosition="start" labelSpacing="spread"
          width="100%" value={enabled && !unavailable} isDisabled={!!unavailable || saving || checking}
          onChange={on => { void change(on); }} />
        {(unavailable || error) && <p role="status">{unavailable || error}</p>}
      </div>}>
    {trigger => <button type="button" className="ib" title={say('알림 설정')} aria-label={say('알림 설정')} {...trigger}>
      <Icon name="gear" />
    </button>}
  </Popover>;
}

interface InboxProps {
  project: string;
  version: number;
  resetVersion: number;
  unread: number;
  navigate: (path: string) => void;
  connectionError: string;
  refresh: () => void;
  openSidebar?: () => void;
}

interface Page {
  version: number;
  depth: number;
  rows: InboxNotice[];
  more: boolean;
}

export function Inbox(props: InboxProps) {
  return <ProjectInbox key={props.project} {...props} />;
}

function ProjectInbox({ project, version, resetVersion, unread, navigate, connectionError, refresh, openSidebar }: InboxProps) {
  const [filter, setFilter] = useState<Filter>('all');
  const [expanded, setExpanded] = useState<number | null>(null);
  const [depth, setDepth] = useState(1);
  const [page, setPage] = useState<Page>({ version: -1, depth: 0, rows: [], more: true });
  const loadPage = useRef<(revision: number, pages: number) => void>(() => {});
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [writeError, setWriteError] = useState('');
  const [markingAll, setMarkingAll] = useState(false);
  const [readVersion, setReadVersion] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let cached: Page = { version: -1, depth: 0, rows: [], more: true };
    let active = false;
    let wanted: { revision: number; pages: number } | null = null;
    loadPage.current = async (revision, pages) => {
      wanted = { revision, pages };
      if (active) return;
      active = true;
      setLoading(true);
      while (wanted && !controller.signal.aborted) {
        const { revision, pages } = wanted;
        wanted = null;
        const fresh = cached.version === revision;
        const rows = fresh ? [...cached.rows] : [];
        let count = fresh ? cached.depth : 0;
        let more = fresh ? cached.more : true;
        try {
          // On events, join the new head to the existing history at a shared decision.
          const history = !fresh && cached.depth > 1 ? cached.rows : [];
          while (!controller.signal.aborted && count < pages && more) {
            const query = new URLSearchParams();
            if (project) query.set('project', project);
            if (rows.length) query.set('before', String(rows[rows.length - 1].id));
            const batch = await request<InboxNotice[]>('/api/inbox?' + query, undefined, controller.signal);
            rows.push(...batch);
            more = batch.length === 200;
            count++;
            const lastId = batch.at(-1)?.id;
            const overlap = lastId === undefined ? -1 : history.findIndex(row => row.id === lastId);
            if (more && overlap >= 0) {
              rows.push(...history.slice(overlap + 1));
              count = Math.max(count, cached.depth);
              more = cached.more;
            }
          }
          if (controller.signal.aborted) return;
          cached = { version: revision, rows, depth: count, more };
          setPage(cached);
          setLoadError('');
        } catch (cause) {
          if (!controller.signal.aborted) setLoadError(errorText(cause));
        }
      }
      active = false;
      if (!controller.signal.aborted) setLoading(false);
    };
    return () => { controller.abort(); };
  }, [project, resetVersion, readVersion]);
  useEffect(() => { loadPage.current(version, depth); }, [project, version, depth, resetVersion, readVersion]);

  async function mark(id?: number) {
    if (id === undefined && errors.length) send('read-error 0')
    if (id !== undefined && id < 0) return send('read-error '+id)
    if (id === undefined) setMarkingAll(true);
    try {
      await request('/api/inbox/read', id === undefined ? { all: true, project } : { ids: [id] });
      setWriteError('');
      setReadVersion(n => n + 1);
      refresh();
    } catch (cause) {
      setWriteError(errorText(cause));
    } finally {
      if (id === undefined) setMarkingAll(false);
    }
  }

  const errors = useDesktop()?.errors ?? []
  const notices = [...page.rows, ...errors.map(e => ({...e,kind:'error' as const,choice:e.text,reason:e.text}))]
    .sort((a,b) => Date.parse(b.recorded_at)-Date.parse(a.recorded_at))
  const counts = { all: notices.length, error:0, intervention: 0, landing: 0, stop: 0, unread };
  for (const row of notices) counts[row.kind]++;
  const groups = new Map<string, typeof notices>();
  for (const row of notices) {
    const matches = filter === 'all' || filter === row.kind ||
      (filter === 'unread' && (!row.read || expanded === row.id));
    if (!matches) continue;
    const label = dayLabel(row.recorded_at);
    if (!groups.has(label)) groups.set(label, []);
    groups.get(label)!.push(row);
  }

  return <main className="main inbox-screen">
    <header className="head">
      {openSidebar && <span className="inbox-sidebar-open"><IconButton name="side" label={say('옆 막대 열기')} onClick={openSidebar} /></span>}
      <h1>{say('받은편지함')}</h1>
      <div className="meta">
        {loading && !page.depth && <span role="status">{say('불러오는 중')}</span>}
        <Button className="btn" label={say('모두 읽음')} variant="secondary" size="sm"
          isDisabled={!unread || markingAll} onClick={() => { void mark(); }} />
        <PushSettings />
      </div>
    </header>
    <div className="filters" role="group" aria-label={say('알림 거르기')}>
      {filters.filter(id => id !== 'error' || errors.length).map(id => <button key={id} className={'fchip' + (filter === id ? ' cur' : '')}
        type="button" aria-pressed={filter === id} onClick={() => { setFilter(id); setExpanded(null); }}>
        {categories[id].dot && <span className={'dot ' + categories[id].dot} />}
        {categories[id].label}
        {counts[id] > 0 && <span className="n" title={page.more && id !== 'unread' ? say('불러온 알림 기준') : undefined}>{counts[id]}</span>}
      </button>)}
    </div>
    <div className="col">
      {[[say('연결'), connectionError], [say('받은편지함'), loadError], [say('읽음'), writeError]].map(([stage, message]) =>
        message && <div className="banner" role="status" key={stage}>
          <span className="dot" /><b>{stage}</b><span className="bt">{message}</span>
          <CopyButton text={message} label={say('진단 복사')} />
        </div>)}
      {Array.from(groups, ([day, rows]) => <section key={day} aria-label={day}>
        <h2 className="day">{day}</h2>
        {rows.map(row => {
          const kind = categories[row.kind];
          const isOpen = expanded === row.id;
          const path = row.kind === 'error' ? undefined : taskPath(row.task,row.origin_conversation);
          return <div key={row.id}>
            <button className={'irow' + (row.read ? ' read' : '')} type="button" aria-expanded={isOpen}
              onClick={() => {
                setExpanded(isOpen ? null : row.id);
                if (!isOpen && !row.read) void mark(row.id);
              }}>
              {row.read ? <span /> : <span className="u" role="img" aria-label={say('안 읽음')} />}
              <span className="k"><span className={'dot ' + kind.dot} />{kind.label}</span>
               {row.kind === 'error' ? <span className="g">{say('Windows 앱')}</span> : <span className="g" title={[row.task, row.task_title].filter(Boolean).join(' ')}><span className="id">{row.task}</span> {row.task_title}</span>}<span className="s">{row.kind === 'stop' ? [row.choice !== 'canceled' && endReason(row.choice), row.reason?.split('\n')[0]].filter(Boolean).join(' · ') : row.choice}</span>
              <time className="w" dateTime={row.recorded_at}>{time.format(new Date(row.recorded_at))}</time>
            </button>
            {isOpen && <div className="iopen">
              <div>{row.reason}</div>
              {path && row.kind !== 'error' && <a href={path} onClick={event => {
                if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
                event.preventDefault();
                navigate(path);
              }}>{say('{task} 보기 →', {task: row.task})}</a>}
            </div>}
          </div>;
        })}
      </section>)}
      {page.more && page.depth > 0 && <Button className="btn inbox-more" label={say('더 보기')} size="sm"
        variant="secondary" isDisabled={loading} onClick={() => setDepth(depth + 1)} />}
    </div>
  </main>;
}
