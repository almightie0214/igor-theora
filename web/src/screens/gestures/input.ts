import { sampleStroke, startStroke } from './recognition';
import type { Action, Stroke } from './recognition';
import type { GesturePreferences } from './preferences';
import { nativeTarget, scrollBox, surfaceOpen } from './targets';

export type Recording = { target: HTMLElement; progress: (stroke: Stroke | null) => void; complete: (sequence: string) => void };
export type Candidate = { id: number; target: Element; box: HTMLElement | null; address: string; stroke: Stroke; recording?: Recording };
export type Preview = { stroke: Stroke; action?: Action; available: boolean };
type Options = { blocked: () => boolean; paint: (preview: Preview | null) => void;
  run: (action: Action, candidate: Candidate, signal: AbortSignal) => Promise<void> };
export class GestureInput {
  private candidate: Candidate | null = null;
  private recording?: Recording;
  private tail?: { id: number; menu: boolean; aux: boolean };
  private request?: AbortController;
  private watch?: MutationObserver;
  constructor(private preferences: GesturePreferences, private options: Options) {}
  record(recording: Recording) {
    this.reset(); this.recording = recording;
    return () => { if (this.recording === recording) { this.reset(); this.recording = undefined; } };
  }
  reset = () => { this.tail = undefined; this.cancel(); };
  cancel = () => {
    const g = this.candidate;
    this.clear(); this.request?.abort(); this.request = undefined;
    g?.recording?.progress(null);
  };
  private clear() {
    const g = this.candidate; this.candidate = null;
    this.options.paint(null);
    if (g?.target.hasPointerCapture?.(g.id)) g.target.releasePointerCapture(g.id);
  }
  private valid(g: Candidate) {
    return g.target.isConnected && (!g.box || g.box.isConnected) && g.address === location.href
      && (!g.recording || g.recording === this.recording && g.recording.target.isConnected && g.recording.target.contains(g.target));
  }
  private action(g: Candidate): Preview {
    const action = this.preferences.read().bindings.find(binding => binding.sequence === g.stroke.sequence)?.action;
    return { stroke: structuredClone(g.stroke), action, available: !!action && (!['top', 'bottom'].includes(action) || !!g.box?.isConnected) };
  }
  private sample(g: Candidate, event: PointerEvent) {
    sampleStroke(g.stroke, event);
    if (g.recording) g.recording.progress(structuredClone(g.stroke));
    else if (g.stroke.sequence) this.options.paint(this.action(g));
  }
  private down = (event: PointerEvent) => {
    if (this.request || this.options.blocked() || document.body.inert || document.hidden) return;
    this.reset();
    const target = event.target;
    if (!(target instanceof Element) || event.pointerType !== 'mouse' || event.button !== 2 || event.buttons !== 2) return;
    if (this.recording ? !this.recording.target.contains(target) : !this.preferences.read().enabled || surfaceOpen() || nativeTarget(target)) return;
    const g: Candidate = { id: event.pointerId, target, box: this.recording ? null : scrollBox(target),
      address: location.href, stroke: startStroke(event), recording: this.recording };
    this.candidate = g; this.tail = { id: g.id, menu: true, aux: true };
    target.setPointerCapture?.(g.id);
  };
  private move = (event: PointerEvent) => {
    const g = this.candidate;
    if (!g || event.pointerId !== g.id) return;
    if (event.buttons !== 2 || !this.valid(g)) { this.reset(); return; }
    this.sample(g, event); event.preventDefault();
  };
  private up = (event: PointerEvent) => {
    const g = this.candidate;
    if (!g || event.pointerId !== g.id) return;
    if (event.button !== 2 || event.buttons !== 0 || !this.valid(g)) { this.reset(); return; }
    this.sample(g, event);
    const { action, available } = this.action(g);
    this.clear();
    if (g.recording) {
      if (g.stroke.sequence) g.recording.complete(g.stroke.sequence);
      else g.recording.progress(null);
    } else if (action && available) {
      const request = new AbortController(); this.request = request;
      void this.options.run(action, g, request.signal).finally(() => { if (this.request === request) this.request = undefined; });
    }
  };
  private tailEvent(event: MouseEvent) {
    const pointer = event as PointerEvent;
    return this.tail && event.button === 2 && (!pointer.pointerType || pointer.pointerType === 'mouse')
      && (pointer.pointerId === undefined || pointer.pointerId === this.tail.id);
  }
  private menu = (event: MouseEvent) => {
    if (!this.tailEvent(event) || !this.tail?.menu) return;
    event.preventDefault(); this.tail.menu = false;
  };
  private aux = (event: MouseEvent) => {
    if (!this.tailEvent(event) || !this.tail?.aux) return;
    event.preventDefault(); event.stopPropagation(); this.tail.aux = false;
  };
  private key = (event: KeyboardEvent) => {
    if (event.key === 'Escape' && this.candidate?.recording) { event.preventDefault(); event.stopPropagation(); }
    if (['Escape', 'ContextMenu', 'F10'].includes(event.key)) this.reset();
  };
  private lost = (event: PointerEvent) => {
    if (event.pointerId === this.candidate?.id && event.target === this.candidate.target) this.reset();
  };
  private pointerCancel = (event: PointerEvent) => { if (event.pointerId === this.candidate?.id) this.reset(); };
  private visibility = () => { if (document.hidden) this.reset(); };
  attach() {
    const handlers = { pointerdown: this.down, pointermove: this.move, pointerup: this.up, contextmenu: this.menu,
      auxclick: this.aux, keydown: this.key, pointercancel: this.pointerCancel, lostpointercapture: this.lost, visibilitychange: this.visibility };
    for (const [type, handler] of Object.entries(handlers)) document.addEventListener(type, handler as EventListener, true);
    window.addEventListener('blur', this.reset);
    const navigation = ['popstate', 'hashchange', 'theora:navigate'];
    navigation.forEach(name => window.addEventListener(name, this.cancel));
    let revision = this.preferences.getSnapshot().revision;
    const remove = this.preferences.subscribe(() => {
      if (revision !== this.preferences.getSnapshot().revision) { revision = this.preferences.getSnapshot().revision; this.reset(); }
    });
    this.watch = new MutationObserver(records => {
      const g = this.candidate;
      if (g && (!this.valid(g) || records.some(record => [...record.removedNodes].some(node => node.contains(g.target) || !!g.box && node.contains(g.box))))) this.cancel();
    });
    this.watch.observe(document.body, { childList: true, subtree: true });
    return () => {
      this.reset(); this.watch?.disconnect(); remove(); window.removeEventListener('blur', this.reset);
      navigation.forEach(name => window.removeEventListener(name, this.cancel));
      for (const [type, handler] of Object.entries(handlers)) document.removeEventListener(type, handler as EventListener, true);
    };
  }
}
