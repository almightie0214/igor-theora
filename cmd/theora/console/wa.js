import {icons} from '/static/views.js';
import {registerIconLibrary} from './webawesome/3.14.0/components/icon/library.js';
import {registerTranslation} from './webawesome/3.14.0/utilities/localize.js';
import en from './webawesome/3.14.0/translations/en.js';
import './webawesome/3.14.0/translations/ja.js';
import simplified from './webawesome/3.14.0/translations/zh-cn.js';
import traditional from './webawesome/3.14.0/translations/zh-tw.js';

// Only first-screen primitives are eager. Screen parts add their explicit imports here,
// and audit their consumed translation keys. No autoloader or document-tree observer.
// Button's spinner and dialog's close action consume these terms.
registerTranslation({...en,$code:'ko',$name:'한국어',$dir:'ltr',loading:'불러오는 중…',close:'닫기'});
// Upstream localization selects language + region, not script. Preserve html lang,
// selecting the Chinese script at this registration boundary instead.
function registerChinese() {
 const source=document.documentElement.lang.toLowerCase()==='zh-hant'?traditional:simplified;
 registerTranslation({...source,$code:'zh'});
}
registerChinese();
new MutationObserver(registerChinese).observe(document.documentElement,{attributes:true,attributeFilter:['lang']});

// The sprite-sheet path bypasses fetch(data:) (blocked by the unchanged CSP).
// Its public mutator supplies Lucide SVG directly: cross-shadow <use> references
// cannot resolve light-DOM symbols consistently. No network or shared DOM sprite.
const system={'chevron-down':'down',xmark:'x'},parsedIcons=new Map();
const resolver=name=>Object.hasOwn(icons,name)?'#theora-wa-'+name:'';
function lucide(svg,host) {
 const name=(host.library==='system'?system[host.name]:null)||host.name;
 if(!Object.hasOwn(icons,name)){svg.replaceChildren();return;}
 if(!parsedIcons.has(name))parsedIcons.set(name,new DOMParser().parseFromString(icons[name].replace('<svg','<svg xmlns="http://www.w3.org/2000/svg"'),'image/svg+xml').documentElement);
 const source=parsedIcons.get(name);
 for(const attribute of source.attributes)if(!['width','height','data-icon','aria-hidden'].includes(attribute.name))svg.setAttribute(attribute.name,attribute.value);
 svg.replaceChildren(...Array.from(source.childNodes,node=>node.cloneNode(true)));
}
registerIconLibrary('default',{spriteSheet:true,resolver,mutator:lucide});
registerIconLibrary('system',{spriteSheet:true,resolver:name=>resolver(system[name]||name),mutator:lucide});

// Spinner exposes its svg part but not the animated indicator. Extend Lit's finalized
// style sheets before any console spinner is created, without changing vendor files.
const {default:Spinner}=await import('./webawesome/3.14.0/components/spinner/spinner.js');
const motion=new CSSStyleSheet();
motion.replaceSync('svg,.indicator{animation-play-state:var(--theora-wa-animation-state,running)}@media(prefers-reduced-motion:reduce){svg,.indicator{animation:none}}');
Spinner.elementStyles=[...Spinner.elementStyles,motion];
function animationVisibility(){document.documentElement.style.setProperty('--theora-wa-animation-state',document.hidden?'paused':'running');}
document.addEventListener('visibilitychange',animationVisibility);animationVisibility();

// Register after the local libraries so upgrading existing elements cannot use CDN defaults.
await import('./webawesome/3.14.0/components/button/button.js');
await import('./webawesome/3.14.0/components/icon/icon.js');
await import('./webawesome/3.14.0/components/tooltip/tooltip.js');
await import('./webawesome/3.14.0/components/badge/badge.js');
await import('./webawesome/3.14.0/components/callout/callout.js');
// Shell input/menus are present at boot. Dialog shares their small primitives and
// must be upgraded before a leave-confirm can interrupt a pending navigation.
await import('./webawesome/3.14.0/components/input/input.js');
await import('./webawesome/3.14.0/components/select/select.js');
await import('./webawesome/3.14.0/components/option/option.js');
await import('./webawesome/3.14.0/components/popover/popover.js');
await import('./webawesome/3.14.0/components/dialog/dialog.js');

// Detail tabs are in the initial shell; their selection is a single WA owner.
await import('./webawesome/3.14.0/components/tab-group/tab-group.js');
await import('./webawesome/3.14.0/components/tab/tab.js');
await import('./webawesome/3.14.0/components/tab-panel/tab-panel.js');
