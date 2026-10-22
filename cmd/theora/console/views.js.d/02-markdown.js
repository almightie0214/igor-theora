// Escape the complete input before any Markdown conversion; raw HTML stays text.
export function md(text) {
 const escaped = esc(text);
 return mdBlocks(escaped.replace(/\r\n?/g,'\n').split('\n'));
}
function mdInline(text) {
 return text.replace(/`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)]+)\)/g, (match,code,bold,label,url)=>{
  if(code!==undefined)return `<code>${code}</code>`;
  if(bold!==undefined)return `<strong>${mdInline(bold)}</strong>`;
  const safe=/^https?:\/\//i.test(url) || !/^(?:[a-z][a-z\d+.-]*:|\/\/|\\)/i.test(url);
  // Browsers strip leading C0 controls when parsing URLs; never emit them.
  return safe && !/[\x00-\x1f\x7f\s\\]/.test(url)?`<a href="${url}" rel="noopener noreferrer">${mdInline(label)}</a>`:mdInline(label);
 });
}
const mdItem = line => /^( {0,4})(-|\d+\.) +(.*)$/.exec(line);
function mdList(lines, start, depth=0) {
 const first=mdItem(lines[start]), indent=first[1].length, tag=first[2]==='-'?'ul':'ol';
 let html=`<${tag}>`, i=start;
 while(i<lines.length) {
  const item=mdItem(lines[i]);
  if(!item || item[1].length!==indent || (item[2]==='-'?'ul':'ol')!==tag)break;
  const check=/^\[([ xX])\] +(.*)$/.exec(item[3]);
  html+='<li>'+(check?`<input type="checkbox" disabled${check[1]!==' '?' checked':''}> ${mdInline(check[2])}`:mdInline(item[3]));i++;
  if(depth===0 && mdItem(lines[i]||'')?.[1].length>indent) {
   const nested=mdList(lines,i,1);html+=nested.html;i=nested.end;
  }
  html+='</li>';
 }
 return {html:html+`</${tag}>`,end:i};
}
function mdVisual(code) {
 const raw=code.replace(/&(?:amp|lt|gt|quot|#39);/g, entity=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[entity]));
 if(raw.length>200000)return `<pre><code>${code}</code></pre>`;
 const colors=typeof document==='undefined'?'':(()=>{
  const style=getComputedStyle(document.documentElement);
  return `color-scheme:${style.colorScheme};`+['--text','--text-sub','--bg-sub','--line','--accent','--done','--warn','--blocked'].map(name=>`${name}:${style.getPropertyValue(name)};`).join('');
 })();
 const head=`<style>:root{${colors}}body{margin:0;background:transparent;color:var(--text);font:400 14px/23px Pretendard,system-ui,"Malgun Gothic",sans-serif}</style><script>(()=>{const height=()=>parent.postMessage({mdVisualHeight:document.documentElement.scrollHeight},'*');addEventListener('load',height);new ResizeObserver(height).observe(document.documentElement);})();</script>`;
 return `<iframe class="md-visual" sandbox="allow-scripts" src="/visual#${encodeURIComponent(head+raw)}" title="그림"></iframe>`;
}
const mdCells = line => line.trim().replace(/^\||(?<!\\)\|$/g,'').split(/(?<!\\)\|/).map(cell=>cell.trim().replace(/\\\|/g,'|'));
// A Markdown table owns no fixed columns, so each ordinal is a column of this text's own
// configuration. The escaped cell text keys the column and names it for assistive tech, while
// the existing inline conversion supplies what the head shows.
function mdTable(head,rows) {
 const cols=head.map((_,n)=>String(n));
 const columns=Object.fromEntries(head.map((cell,n)=>[String(n),{label:cell,head:mdInline(cell),min:64,width:64}]));
 const def={name:'markdown',label:'Markdown',class:'markdown-table',dom:true,memory:'page',cols,room:cols.at(-1),saved:cols.slice(0,-1),columns,sorts:Object.fromEntries(cols.map(key=>[key,'asc']))};
 return tableFrame(def,'',rows,{arrow:icons.down});
}
function mdBlocks(lines) {
 let html='', i=0;
 while(i<lines.length) {
  const line=lines[i];
  if(!line.trim()){i++;continue;}
  if(/^```/.test(line)) {
   const code=[];i++;
   while(i<lines.length && !/^```\s*$/.test(lines[i]))code.push(lines[i++]);
   const body=code.join('\n');
   html+=/^```(?:svg|html)$/.test(line)?mdVisual(body):`<pre><code>${body}</code></pre>`;if(i<lines.length)i++;continue;
  }
  const heading=/^(#{1,4}) +(.*)$/.exec(line);
  if(heading){html+=`<h${heading[1].length}>${mdInline(heading[2])}</h${heading[1].length}>`;i++;continue;}
  if(/^&gt; ?/.test(line)) {
   const quote=[];while(i<lines.length && /^&gt; ?/.test(lines[i]))quote.push(lines[i++].replace(/^&gt; ?/,''));
   html+=`<blockquote>${mdBlocks(quote)}</blockquote>`;continue;
  }
  if(line.includes('|') && i+1<lines.length && mdCells(lines[i+1]).every(cell=>/^:?-{3,}:?$/.test(cell))) {
   const head=mdCells(line),rows=[];i+=2;
   while(i<lines.length && lines[i].includes('|'))rows.push('<tr>'+mdCells(lines[i++]).map((cell,n)=>`<td data-col="${n}">${mdInline(cell)}</td>`).join('')+'</tr>');
   html+=mdTable(head,rows.join(''));continue;
  }
  if(mdItem(line)){const list=mdList(lines,i);html+=list.html;i=list.end;continue;}
  const paragraph=[line];i++;
  while(i<lines.length && lines[i].trim() && !/^(?:#{1,4} |```|&gt;)/.test(lines[i]) && !mdItem(lines[i])) {
   if(lines[i].includes('|') && lines[i+1] && mdCells(lines[i+1]).every(cell=>/^:?-{3,}:?$/.test(cell)))break;
   paragraph.push(lines[i++]);
  }
  html+=`<p>${mdInline(paragraph.join('\n'))}</p>`;
 }
 return html;
}
