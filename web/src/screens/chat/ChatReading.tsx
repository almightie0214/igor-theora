import { Component, createRef } from 'react';
import type { ReactNode } from 'react';
import { Button } from '@astryxdesign/core/Button';
import { t } from '../../app/language';

type Position = { top: number; bottom: boolean; anchor?: string; offset?: number };
export type ScrollTarget = { id: number; key: string };
type Props = { owner: string; active: boolean; scrollTarget?: ScrollTarget | null; children: ReactNode };
const initial = (): Position => ({ top: 0, bottom: true });

/** Capture before mutation, never measure a hidden pane, and keep each source/target's place. */
export class ChatReading extends Component<Props, { following: boolean }> {
  state = { following: true };
  private thread = createRef<HTMLDivElement>();
  private content = createRef<HTMLDivElement>();
  private places = new Map<string, Position>();
  private sizes?: ResizeObserver;
  private height = 0;
  private handledScroll = 0;
  getSnapshotBeforeUpdate(previous: Props) {
    if (previous.active) this.capture(previous.owner);
    return null;
  }
  componentDidMount() {
    this.sizes = new ResizeObserver(this.restore);
    if (this.thread.current) this.sizes.observe(this.thread.current);
    if (this.content.current) this.sizes.observe(this.content.current);
    if (!this.applyScrollTarget()) this.restore();
  }
  componentDidUpdate() { if (!this.applyScrollTarget()) this.restore(); }
  componentWillUnmount() { this.sizes?.disconnect(); }
  private shown() { return this.props.active && !this.thread.current?.closest('[hidden],[inert]'); }
  private applyScrollTarget() {
    const target = this.props.scrollTarget, node = this.thread.current;
    if (!target || target.id === this.handledScroll || !node || !this.shown()) return false;
    const anchor = [...node.querySelectorAll<HTMLElement>('[data-reading-key]')].find(child => child.dataset.readingKey === target.key);
    if (!anchor) return false;
    this.handledScroll = target.id;
    const box = node.getBoundingClientRect(), rect = anchor.getBoundingClientRect();
    if (box.height > 0 && node.scrollHeight > node.clientHeight) {
      const desired = Math.max(0, (node.clientHeight - rect.height) / 2);
      node.scrollTop = Math.max(0, Math.min(node.scrollHeight - node.clientHeight, node.scrollTop + (rect.top - box.top - desired)));
    }
    anchor.scrollIntoView?.({ block: 'center' });
    this.height = node.scrollHeight;
    this.capture();
    const following = this.places.get(this.props.owner)?.bottom ?? true;
    if (following !== this.state.following) this.setState({ following });
    return true;
  }
  private capture(owner = this.props.owner) {
    const node = this.thread.current;
    if (!node || node.closest('[hidden],[inert]')) return;
    const top = node.getBoundingClientRect().top;
    const anchor = [...node.querySelectorAll<HTMLElement>('[data-reading-key]')].find(child => child.getBoundingClientRect().bottom > top);
    this.places.set(owner, { top: node.scrollTop, bottom: node.scrollHeight - node.scrollTop - node.clientHeight < 40,
      anchor: anchor?.dataset.readingKey, offset: anchor ? anchor.getBoundingClientRect().top - top : undefined });
  }
  private restore = () => {
    const node = this.thread.current;
    if (!node || !this.shown()) return;
    const position = this.places.get(this.props.owner) ?? initial();
    const anchor = [...node.querySelectorAll<HTMLElement>('[data-reading-key]')].find(child => child.dataset.readingKey === position.anchor);
    if (position.bottom) node.scrollTop = node.scrollHeight;
    else if (anchor && position.offset !== undefined) node.scrollTop += anchor.getBoundingClientRect().top - node.getBoundingClientRect().top - position.offset;
    else node.scrollTop = position.top;
    this.height = node.scrollHeight;
    if (this.state.following !== position.bottom) this.setState({ following: position.bottom });
  };
  private scroll = () => {
    const node = this.thread.current;
    if (!node || !this.shown()) return;
    if (this.height !== node.scrollHeight) { this.restore(); return; }
    this.capture();
    const following = this.places.get(this.props.owner)?.bottom ?? true;
    if (following !== this.state.following) this.setState({ following });
  };
  private jump = () => { this.places.set(this.props.owner, initial()); this.restore(); };
  render() {
    return <>
      <div ref={this.thread} className="chat-thread" role="region" aria-label={t('내용')} tabIndex={0}
        onScroll={this.scroll} onLoadCapture={this.restore}>
        <div ref={this.content} className="chat-messages">{this.props.children}</div>
      </div>
      {!this.state.following && <Button variant="secondary" size="sm" className="chat-jump" label={t('새 응답으로 이동')} onClick={this.jump} />}
    </>;
  }
}
