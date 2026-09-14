// Small, inert Markdown renderer for agent prose. Never interprets HTML or embeds.
export function logText(source) {
  const root = document.createElement('div'); root.className = 'log-prose';
  const lines = String(source).split('\n');
  let paragraph = [], code = null, list = null;
  const flush = () => { if (paragraph.length) { const p = document.createElement('p'); inline(p, paragraph.join('\n')); root.append(p); paragraph = []; } list = null; };
  for (const line of lines) {
    if (line.trimStart().startsWith('```')) {
      flush();
      if (code) { root.append(code); code = null; }
      else { code = document.createElement('pre'); code.className = 'log-code'; }
      continue;
    }
    if (code) { code.textContent += line + '\n'; continue; }
    const heading = /^(#{1,6})\s+(.+)$/.exec(line), bullet = /^\s*(?:[-*+] |\d+\. )(.+)$/.exec(line);
    if (heading) { flush(); const h = document.createElement('h6'); inline(h, heading[2]); root.append(h); }
    else if (bullet) {
      if (!list) { flush(); list = document.createElement('ul'); root.append(list); }
      const li = document.createElement('li'); inline(li, bullet[1]); list.append(li);
    } else if (!line.trim()) flush();
    else { if (list) flush(); paragraph.push(line); }
  }
  flush(); if (code) root.append(code);
  return root;
}

function inline(node, value) {
  const tokens = /(`[^`\n]+`|\*\*[^*\n]+\*\*|\[[^\]\n]+\]\([^\s)]+\))/g;
  let start = 0;
  for (const match of value.matchAll(tokens)) {
    node.append(document.createTextNode(value.slice(start, match.index)));
    const token = match[0]; let child;
    if (token.startsWith('`')) { child = document.createElement('code'); child.textContent = token.slice(1, -1); }
    else if (token.startsWith('**')) { child = document.createElement('strong'); child.textContent = token.slice(2, -2); }
    else {
      const parts = /^\[([^\]]+)\]\((.+)\)$/.exec(token);
      let safe = false; try { safe = ['https:', 'http:'].includes(new URL(parts[2]).protocol); } catch {}
      child = document.createElement(safe ? 'a' : 'span'); child.textContent = parts[1];
      if (safe) { child.href = parts[2]; child.target = '_blank'; child.rel = 'noopener noreferrer'; }
    }
    node.append(child); start = match.index + token.length;
  }
  node.append(document.createTextNode(value.slice(start)));
}
