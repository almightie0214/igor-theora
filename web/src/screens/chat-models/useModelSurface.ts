import { useCallback, useEffectEvent, useLayoutEffect, useRef } from 'react';
import type { RefObject } from 'react';

export type ModelComposerRefs = {
  /** The complete compose box, including its control row (not just the textarea). */
  composeRef: RefObject<HTMLElement | null>;
  inputRef: RefObject<HTMLTextAreaElement | null>;
  /** The available conversation region, excluding its header. */
  conversationRef: RefObject<HTMLElement | null>;
};

export function useModelKeyboard(inputRef: ModelComposerRefs['inputRef']) {
  const height = useRef(0);
  const measure = useCallback(() => {
    const view = window.visualViewport;
    if (document.activeElement !== inputRef.current || !view || view.scale !== 1) return;
    const keyboard = window.innerHeight - view.height;
    if (Number.isFinite(keyboard) && keyboard > 0 && view.height > 0) height.current = keyboard;
  }, [inputRef]);
  return { height, measure };
}

// Register before tooltip effects: a tooltip must not consume the settings' Esc.
export function useModelDismissal(surface: RefObject<HTMLElement | null>, button: RefObject<HTMLButtonElement | null>,
  input: ModelComposerRefs['inputRef'], close: (restore?: boolean) => void) {
  const escape = useEffectEvent((event: KeyboardEvent) => {
    if (event.key !== 'Escape' || event.isComposing || !(event.target instanceof Element)) return;
    if (event.target.closest('.chat-model-list-surface')) return;
    if (!surface.current?.contains(event.target) && event.target !== button.current) return;
    event.preventDefault(); event.stopPropagation(); close();
  });
  const leave = useEffectEvent(() => close(false));
  useLayoutEffect(() => {
    const textarea = input.current;
    document.addEventListener('keydown', escape, true);
    textarea?.addEventListener('focus', leave);
    textarea?.addEventListener('pointerdown', leave);
    return () => {
      document.removeEventListener('keydown', escape, true);
      textarea?.removeEventListener('focus', leave);
      textarea?.removeEventListener('pointerdown', leave);
    };
  }, [surface, button, input]);
}

function dockClearance(compose: HTMLElement) {
  const nav = compose.closest('.console-shell')?.querySelector<HTMLElement>('.shell-bottom-nav');
  return nav?.getBoundingClientRect().height || 0;
}

/** Only the touch exception needs geometry beyond React Aria's anchor/collision handling. */
export function useModelDock(open: boolean, touch: boolean, refs: ModelComposerRefs,
  surfaceRef: RefObject<HTMLElement | null>, keyboard: RefObject<number>) {
  const { composeRef, inputRef, conversationRef } = refs;
  useLayoutEffect(() => {
    const compose = composeRef.current, surface = surfaceRef.current, conversation = conversationRef.current;
    if (!open || !touch || !compose || !surface || !conversation) return;
    let active = true;
    const update = () => {
      if (!active) return;
      const view = window.visualViewport;
      const visible = view?.scale === 1 && view.height > 0 ? view.height : window.innerHeight;
      const clearance = dockClearance(compose);
      const available = Math.max(0, Math.min(visible - clearance - 16, conversation.getBoundingClientRect().height - 115));
      const size = Math.min(keyboard.current || visible * .4, available);
      surface.style.setProperty('--chat-panel-height', `${size}px`);
      surface.style.setProperty('--chat-dock-clearance', `${clearance}px`);
      compose.style.setProperty('--chat-model-panel', `${size}px`);
    };
    compose.setAttribute('data-chat-model-docked', '');
    update();
    const later = () => queueMicrotask(update);
    const resize = new ResizeObserver(update);
    resize.observe(conversation);
    const mutations = new MutationObserver(later);
    mutations.observe(compose.closest('.console-shell') || conversation, { childList: true, subtree: true, attributes: true, attributeFilter: ['hidden', 'class'] });
    document.addEventListener('focusin', later);
    document.addEventListener('focusout', later);
    window.addEventListener('resize', update);
    window.visualViewport?.addEventListener('resize', update);
    window.visualViewport?.addEventListener('scroll', update);
    return () => {
      active = false;
      resize.disconnect(); mutations.disconnect();
      document.removeEventListener('focusin', later);
      document.removeEventListener('focusout', later);
      window.removeEventListener('resize', update);
      window.visualViewport?.removeEventListener('resize', update);
      window.visualViewport?.removeEventListener('scroll', update);
      compose.removeAttribute('data-chat-model-docked');
      compose.style.removeProperty('--chat-model-panel');
    };
  }, [open, touch, composeRef, inputRef, conversationRef, surfaceRef, keyboard]);
}
