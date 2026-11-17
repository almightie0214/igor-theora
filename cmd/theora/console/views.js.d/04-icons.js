const icon = (name,body,width='2.25') => `<svg data-icon="${name}" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${width}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
export const icons = {
 play: icon('play','<path d="M6 3l14 9-14 9z"/>'),
 square: icon('square','<rect x="4" y="4" width="16" height="16" rx="2"/>'),
 pause: icon('pause','<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>'),
 playall: icon('playall','<path d="M3 6h11M3 12h7M3 18h7"/><path d="M15 10l6 4-6 4z"/>'),
 retry: icon('retry','<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>'),
 minimize: icon('minimize','<path d="M5.25 12.75H18.75"/>','1.5'),
 maximize: icon('maximize','<rect x="5.25" y="5.25" width="13.5" height="13.5"/>','1.5'),
 restore: icon('restore','<rect x="5.25" y="8.25" width="10.5" height="10.5"/><path d="M8.25 8.25V5.25H18.75V15.75H15.75"/>','1.5'),
 close: icon('close','<path d="M5.25 5.25L18.75 18.75M18.75 5.25L5.25 18.75"/>','1.5'),
 plus: icon('plus','<path d="M5 12h14M12 5v14"/>'),
 refresh: icon('refresh','<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>'),
 send: icon('send','<path d="M14.54 21.69a.5.5 0 0 0 .94-.03l6.5-19a.5.5 0 0 0-.64-.64l-19 6.5a.5.5 0 0 0-.03.94l7.93 3.18a2 2 0 0 1 1.11 1.11z"/><path d="M21.85 2.15 10.91 13.09"/>'),
 arrowUp: icon('arrowUp','<path d="M12 19V5M5 12l7-7 7 7"/>','1.5'),
 clip: icon('clip','<path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/>'),
 copy: icon('copy','<rect x="8" y="8" width="14" height="14" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>'),
 pencil: icon('pencil','<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/>'),
 trash: icon('trash','<path d="M3 6h18M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>'),
 x: icon('x','<path d="M18 6 6 18M6 6l12 12"/>'),
 code: icon('code','<path d="m16 18 6-6-6-6M8 6l-6 6 6 6"/>'),
 zap: icon('zap','<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>'),
 link: icon('link','<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>'),
 key: icon('key','<circle cx="7.5" cy="15.5" r="5.5"/><path d="m21 2-9.6 9.6M15.5 7.5l3 3L22 7l-3-3"/>'),
 eye: icon('eye','<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/>'),
 eyeOff: icon('eyeOff','<path d="m3 3 18 18M10.6 5.1 12 5c6.5 0 10 7 10 7a18 18 0 0 1-3 4M6.3 6.3A20 20 0 0 0 2 12s3.5 7 10 7a12 12 0 0 0 5.7-1.3M9.9 9.9a3 3 0 0 0 4.2 4.2"/>'),
 power: icon('power','<path d="M12 2v10M18.4 6.6a9 9 0 1 1-12.77.04"/>'),
 filter: icon('filter','<path d="M22 3H2l8 9.46V19l4 2v-8.54z"/>'),
 checkcheck: icon('checkcheck','<path d="M18 6 7 17l-5-5M22 10l-7.5 7.5L13 16"/>'),
 reply: icon('reply','<path d="M9 17l-5-5 5-5M20 18v-2a4 4 0 0 0-4-4H4"/>'),
 forward: icon('forward','<path d="M15 17l5-5-5-5M4 18v-2a4 4 0 0 1 4-4h12"/>'),
 expand: icon('expand','<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>'),
 collapse: icon('collapse','<path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7"/>'),
 panel: icon('panel','<rect x="3.75" y="3.75" width="16.5" height="16.5" rx="2"/><path d="M15.75 3.75V20.25"/>','1.5'),
 down: icon('down','<path d="m6 9 6 6 6-6"/>'),
 newchat: icon('newchat','<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.375 2.625a1 1 0 0 1 3 3l-9.013 9.014a2 2 0 0 1-.853.505l-2.873.84a.5.5 0 0 1-.62-.62l.84-2.873a2 2 0 0 1 .506-.852z"/>'),
 bell: icon('bell','<path d="M10.268 21a2 2 0 0 0 3.464 0M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>'),
 alert: icon('alert','<circle cx="12" cy="12" r="10"/><path d="M12 8v4M12 16h.01"/>'),
 triangle: icon('triangle','<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4M12 17h.01"/>'),
 check: icon('check','<path d="M20 6 9 17l-5-5"/>'),
 list: icon('list','<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>'),
 rank: icon('rank','<path d="M11 5h10M11 12h10M11 19h10M4 4h1v5M4 9h2M6.5 20H3.9c0-1 2.6-2.4 2.6-3.5a1.5 1.5 0 0 0-3 0"/>'),
 layers: icon('layers','<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65M22 12.65l-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>'),
 users: icon('users','<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/><circle cx="9" cy="7" r="4"/>'),
 cpu: icon('cpu','<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6" rx="1"/><path d="M9 1v3M15 1v3M9 20v3M15 20v3M20 9h3M20 14h3M1 9h3M1 14h3"/>'),
 graph: icon('graph','<circle cx="12" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><circle cx="18" cy="6" r="3"/><path d="M18 9v2c0 .6-.4 1-1 1H7c-.6 0-1-.4-1-1V9M12 12v3"/>'),
 more: icon('more','<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>'),
 grip: icon('grip','<circle cx="9" cy="5" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="9" cy="19" r="1"/><circle cx="15" cy="5" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="15" cy="19" r="1"/>'),
 folder: icon('folder','<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>'),
 board: icon('board','<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 3v18M15 3v18"/>'),
 chat: icon('chat','<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>'),
 chart: icon('chart','<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="m19 9-5 5-4-4-3 3"/>'),
 compare: icon('compare','<path d="M12 3v18M7 21h10M3 7h18M6 7l-3 7a3 3 0 0 0 6 0zM18 7l-3 7a3 3 0 0 0 6 0z"/>'),
 settings: icon('settings','<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>'),
 search: icon('search','<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>'),
 spinner: icon('spinner','<path d="M21 12a9 9 0 1 1-6.22-8.56"/>'),
 globe: icon('globe','<circle cx="12" cy="12" r="10"/><path d="M2 12h20M12 2a18 18 0 0 1 0 20 18 18 0 0 1 0-20"/>'),
 moon: icon('moon','<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>'),
};
export const chevron = folded => `<span class="chevron ${folded?'folded':''}">${icons.down}</span>`;
const buttonTone = attrs => /\b(?:btn-danger|menu-danger)\b/.test(attrs)?'danger':/\bbtn-accent\b/.test(attrs)?'brand':'neutral';
const buttonAppearance = attrs => /\bbtn-accent\b/.test(attrs)?'accent':'outlined';
const buttonLabel = (text,attrs) => {
 const label=attrs.match(/(?:^|\s)aria-label="([^"]*)"/)?.[1];
 // Attribute entities are already encoded; only literal '<' changes meaning in text content.
 return label===undefined?esc(text):`<span class="button-label" aria-hidden="true">${esc(text)}</span><span class="button-name">${label.replaceAll('<','&lt;')}</span>`;
};
export const smallButton = (text,attrs='') => `<wa-button size="s" variant="${buttonTone(attrs)}" appearance="${buttonAppearance(attrs)}" ${attrs.includes('class="')?attrs.replace('class="','class="small-label '):'class="small-label" '+attrs}>${buttonLabel(text,attrs)}</wa-button>`;
export function sourceParts(text) {
 const raw=String(text??''), mark=raw.match(/… (\d+)자 더 \(원문 보기\)$/);
 if(!mark)return {text:raw,cut:0};
 const kept=raw.slice(0,mark.index);
 return {text:kept,cut:[...kept].length};
}
export function sourceBox(text,wrap=true,kind='') {
 const part=sourceParts(text);
 const cut=part.cut?`<p class="source-cut callout">${icons.alert}<span>${t('원문이 {0}자에서 잘렸습니다',part.cut)}</span></p>`:'';
 return `<div class="source-box${wrap?'':' source-code'}"${kind?` data-source="${esc(kind)}"`:''}><button type="button" class="icon-btn source-copy" aria-label="${t('원문 복사')}">${icons.copy}</button><pre data-user class="source-text">${esc(part.text)}</pre></div>${cut}`;
}
