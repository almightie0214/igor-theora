import { lexer } from './marked.js';

// Marked supplies GFM tokens only. Build inert DOM rather than trusting generated
// HTML: model output cannot add scripts, event handlers, styles or remote embeds.
export function logText(source) {
  const root = document.createElement('div'); root.className = 'log-prose';
  blocks(root, lexer(String(source), { gfm: true, breaks: true }));
  return root;
}
const element = (tag, value) => { const el = document.createElement(tag); if (value !== undefined) el.textContent = value; return el; };
function decoded(value) {
  const text = document.createElement('textarea');
  text.innerHTML = String(value ?? '').replaceAll('<', '&lt;');
  return text.value;
}
function blocks(parent, tokens) {
  for (const token of tokens) {
    let child;
    switch (token.type) {
      case 'space':
        // A blank line separates blocks; preserve additional author-supplied
        // blank lines without adding the renderer's own paragraph gaps.
        for (let i = 2; i < (token.raw.match(/\n/g) || []).length; i++) parent.append(element('br'));
        continue;
      case 'def': case 'checkbox': continue;
      case 'heading': child = element('h' + token.depth); inline(child, token.tokens); break;
      case 'paragraph': case 'text': child = element('p'); inline(child, token.tokens || [{type:'text',text:token.text}]); break;
      case 'code':
        child = element('pre'); child.className = 'log-code'; child.append(element('code', token.text));
        if (token.lang) child.title = token.lang;
        break;
      case 'blockquote': child = element('blockquote'); blocks(child, token.tokens); break;
      case 'list': child = list(token); break;
      case 'table': child = table(token); break;
      case 'hr': child = element('hr'); break;
      default: child = element('p', token.raw || token.text || ''); child.className = 'markdown-literal';
    }
    parent.append(child);
  }
}
function inline(parent, tokens) {
  for (const token of tokens) {
    let child;
    switch (token.type) {
      case 'br': child = element('br'); break;
      case 'strong': case 'em': case 'del': child = element(token.type); inline(child, token.tokens); break;
      case 'codespan': child = element('code', token.text); break;
      case 'link': case 'image':
        child = link(token.href, token.title);
        if (token.type === 'image') child.textContent = '이미지: ' + decoded(token.text);
        else inline(child, token.tokens);
        break;
      case 'html': child = document.createTextNode(token.raw); break;
      default:
        if (token.tokens) { inline(parent, token.tokens); continue; }
        child = document.createTextNode(decoded(token.text || token.raw || ''));
    }
    parent.append(child);
  }
}
function link(href, title) {
  let safe = false;
  const value = decoded(href);
  try { safe = ['https:', 'http:', 'mailto:'].includes(new URL(value, location.href).protocol); } catch {}
  const el = element(safe ? 'a' : 'span');
  if (safe) { el.href = value; el.rel = 'noopener noreferrer'; el.target = '_blank'; }
  if (title) el.title = decoded(title);
  return el;
}
function list(token) {
  const el = element(token.ordered ? 'ol' : 'ul');
  if (token.ordered) el.start = token.start;
  for (const item of token.items) {
    const li = element('li');
    if (item.task) {
      const checkbox = element('input'); checkbox.type = 'checkbox'; checkbox.disabled = true; checkbox.checked = item.checked;
      checkbox.setAttribute('aria-label', item.checked ? '완료 항목' : '미완료 항목'); li.append(checkbox); li.className = 'markdown-task';
    }
    blocks(li, item.tokens); el.append(li);
  }
  return el;
}
function table(token) {
  const wrapper = element('div'); wrapper.className = 'markdown-table';
  const el = element('table'), head = element('thead'), body = element('tbody');
  const row = (cells, heading) => {
    const tr = element('tr');
    for (const [i, cell] of cells.entries()) {
      const td = element(heading ? 'th' : 'td'); if (heading) td.scope = 'col';
      if (token.align[i]) td.style.textAlign = token.align[i];
      inline(td, cell.tokens); tr.append(td);
    }
    return tr;
  };
  head.append(row(token.header, true));
  for (const cells of token.rows) body.append(row(cells, false));
  el.append(head, body); wrapper.append(el); return wrapper;
}
