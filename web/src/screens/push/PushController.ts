import { t } from '../../app/language';
import type { ApiClient } from '../../data';
import { applicationKey } from './browser';
import type { Device, Manager, PushBrowser, Subscription } from './browser';

type Status = { supported: boolean; active: boolean; public_key: string };
type Snapshot = { ready: boolean; busy: boolean; active: boolean; canDisable: boolean; denied: boolean; message: string };

export class PushController {
  private state: Snapshot = { ready: false, busy: false, active: false, canDisable: false, denied: false, message: t('알림 상태 확인 중…') };
  private listeners = new Set<() => void>();
  private pending: Promise<void> | null = null;
  private device: Device | null = null;
  private recovery: Device | null = null;
  private subscription: Subscription | null = null;
  private manager: Manager | null = null;
  private key = '';
  constructor(private api: ApiClient, private browser: PushBrowser) {}
  getSnapshot = () => this.state;
  settle = async () => { await this.pending; };
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  private update(patch: Partial<Snapshot>) {
    this.state = { ...this.state, ...patch, canDisable: !!(this.device || this.subscription),
      denied: this.browser.unavailable() ? false : this.browser.permission() === 'denied' };
    this.listeners.forEach(listener => listener());
  }
  private work(job: () => Promise<void>) {
    if (this.pending) return this.pending;
    this.update({ busy: true });
    this.pending = job().finally(() => { this.pending = null; this.update({ busy: false }); });
    return this.pending;
  }
  prepare = () => this.work(async () => {
    this.update({ ready: false });
    const missing = this.browser.unavailable();
    if (missing) {
      this.update({ message: missing === 'install' ? t('홈 화면에 앱을 추가한 뒤 알림을 켜세요.') : t('이 기기는 알림을 지원하지 않습니다.') });
      return;
    }
    try {
      // A failed storage write + failed compensation leaves a removable device only in memory.
      const saved = this.recovery ?? await this.browser.record();
      const status = await this.api.get<Status>('/api/push' + (saved ? '?device=' + encodeURIComponent(saved.device) : ''));
      if (!status.supported) { this.update({ message: t('이 주소에서는 알림을 지원하지 않습니다.') }); return; }
      this.manager = await this.browser.manager();
      this.subscription = await this.manager.getSubscription();
      this.device = saved; this.key = status.public_key;
      const active = !!(status.active && this.subscription && saved);
      this.update({ ready: true, active, message: this.browser.permission() === 'denied'
        ? t('알림 권한이 거부되었습니다. 기기 설정에서 허용하세요.')
        : active ? t('이 기기에서 알림을 받습니다.') : t('이 기기 알림이 꺼져 있습니다.') });
    } catch { this.update({ message: t('알림 상태를 확인하지 못했습니다. 다시 여세요.') }); }
  });
  enable = () => {
    if (!this.state.ready || this.state.active || this.state.denied) return Promise.resolve();
    return this.work(async () => {
      try {
        const permission = await this.browser.requestPermission();
        if (permission !== 'granted') {
          this.update({ message: permission === 'denied' ? t('알림 권한이 거부되었습니다. 기기 설정에서 허용하세요.') : t('알림 권한을 허용하지 않았습니다.') }); return;
        }
        this.subscription ??= await this.manager!.subscribe({ userVisibleOnly: true, applicationServerKey: applicationKey(this.key) });
        const { p256dh, auth } = this.subscription.toJSON().keys!;
        const { device } = await this.api.post<Device>('/settings/push/subscribe', { endpoint: this.subscription.endpoint, p256dh, auth });
        if (!await this.saveDevice({ device })) return;
        this.update({ active: true, message: t('이 기기에서 알림을 받습니다.') });
      } catch { this.update({ message: t('알림을 등록하지 못했습니다. 다시 시도하세요.') }); }
    });
  };
  private async saveDevice(device: Device) {
    try { await this.browser.record(device); this.device = device; this.recovery = null; return true; }
    catch {
      try { await this.api.post('/settings/push/unsubscribe', device); }
      catch { this.device = this.recovery = device; this.update({ message: t('기기 저장과 서버 해제에 실패했습니다. 이 기기 알림 끄기를 다시 시도하세요.') }); return false; }
      this.recovery = null;
      this.update({ message: t('기기에 알림 정보를 저장하지 못해 서버 구독을 해제했습니다.') }); return false;
    }
  }
  disable = () => {
    if (!this.state.ready || !this.state.canDisable) return Promise.resolve();
    return this.work(async () => {
      try {
        if (this.device) await this.api.post('/settings/push/unsubscribe', this.device);
        this.recovery = null;
        this.update({ active: false });
        if (this.subscription) {
          try {
            if (!await this.subscription.unsubscribe()) throw new Error('unsubscribe failed');
            this.subscription = null;
          } catch { this.update({ message: t('서버 알림은 껐지만 브라우저 구독을 해제하지 못했습니다. 다시 시도하세요.') }); return; }
        }
        await this.browser.record(null); this.device = null;
        this.update({ message: t('이 기기 알림이 꺼져 있습니다.') });
      } catch { this.update({ message: t('알림을 끄지 못했습니다. 다시 시도하세요.') }); }
    });
  };
  test = () => {
    if (!this.state.ready || !this.state.active || !this.device) return Promise.resolve();
    return this.work(async () => {
      try { await this.api.post('/settings/push/test', this.device!); this.update({ message: t('테스트 알림을 전송 서비스에 보냈습니다.') }); }
      catch { this.update({ message: t('테스트 알림을 보내지 못했습니다. 다시 시도하세요.') }); }
    });
  };
}
