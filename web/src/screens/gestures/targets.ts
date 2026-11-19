export function scrollBox(target: Element) {
  for (let node: Element | null = target; node; node = node.parentElement) {
    if (node instanceof HTMLElement && ['auto', 'scroll'].includes(getComputedStyle(node).overflowY) && node.scrollHeight > node.clientHeight) return node;
  }
  return null;
}
export function nativeTarget(target: Element) {
  if (String(window.getSelection() ?? '')) return true;
  if (target.closest('input,textarea,select,[contenteditable],a[href],img,image,[role="img"]')) return true;
  for (let node: Element | null = target; node; node = node.parentElement) {
    const style = getComputedStyle(node);
    const region = style.getPropertyValue('app-region') || style.getPropertyValue('-webkit-app-region');
    if (region === 'no-drag') return false;
    if (region === 'drag') return true;
  }
  return false;
}
export function surfaceOpen() {
  return Boolean(document.querySelector('[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"], :popover-open, dialog[open]'));
}
