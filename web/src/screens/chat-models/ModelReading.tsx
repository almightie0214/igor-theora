import { Component } from 'react';
import type { ReactNode, RefObject } from 'react';

type Props = { mode: string; docked: boolean; surface: RefObject<HTMLElement | null>; children: ReactNode };
type Reading = { option: HTMLElement; offset: number };

function scrollOwner(surface: HTMLElement | null, docked: boolean) {
  return docked ? surface : surface?.querySelector<HTMLElement>('.chat-model-results') ?? null;
}

/** CSS can clear scrollTop when an old scroll owner becomes overflow:visible.
 * Capture a readable option below sticky headers before the mode commit, then
 * transfer its reading-area offset after the child's dock measurement and focus
 * effects, rather than copying obsolete scroll-owner pixels. */
export class ModelReading extends Component<Props, object, Reading | null> {
  getSnapshotBeforeUpdate(previous: Props): Reading | null {
    if (previous.mode === this.props.mode) return null;
    const surface = this.props.surface.current;
    const owner = scrollOwner(surface, previous.docked);
    if (!surface || !owner || owner.closest('[hidden]')) return null;
    const viewport = owner.getBoundingClientRect();
    const start = viewport.top + owner.clientTop + (parseFloat(getComputedStyle(owner).paddingTop) || 0);
    const readingTop = [...surface.querySelectorAll<HTMLElement>('.chat-model-provider')].reduce((top, header) => {
      const rect = header.getBoundingClientRect();
      return rect.top <= start && rect.bottom > top ? rect.bottom : top;
    }, start);
    const options = [...surface.querySelectorAll<HTMLElement>('[role=option]')];
    const option = options.find(node => {
      const rect = node.getBoundingClientRect();
      return rect.top >= readingTop && rect.bottom <= viewport.bottom;
    }) || options.find(node => {
      const rect = node.getBoundingClientRect();
      return rect.bottom > readingTop && rect.top < viewport.bottom;
    });
    return option ? { option, offset: option.getBoundingClientRect().top - readingTop } : null;
  }
  componentDidUpdate(_previous: Props, _state: object, reading: Reading | null) {
    const owner = scrollOwner(this.props.surface.current, this.props.docked);
    if (!reading?.option.isConnected || !owner) return;
    const rect = reading.option.getBoundingClientRect();
    const header = reading.option.closest('.chat-model-section')?.querySelector<HTMLElement>('.chat-model-provider');
    const inset = owner.clientTop + (parseFloat(getComputedStyle(owner).paddingTop) || 0) + (header?.getBoundingClientRect().height || 0);
    const offset = Math.max(1 - rect.height, Math.min(reading.offset, Math.max(0, owner.clientHeight - rect.height - inset)));
    owner.scrollTop += rect.top - owner.getBoundingClientRect().top - inset - offset;
  }
  render() { return this.props.children; }
}
