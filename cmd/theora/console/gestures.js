export const actions=Object.freeze(['back','forward','top','bottom','reload','new-chat','tasks','done','usage','settings']);

export function normalizeSequence(value) {
 if(typeof value!=='string')throw new TypeError('invalid sequence');
 const sequence=value.replace(/\s/g,'').replace(/[lrud]/g,c=>c.toUpperCase()).replace(/[←→↑↓]/g,c=>({'←':'L','→':'R','↑':'U','↓':'D'}[c]));
 if(!/^[LRUD]+$/.test(sequence))throw new TypeError('invalid sequence');
 return sequence.replace(/([LRUD])\1+/g,'$1');
}

export function startStroke(point) {
 return {x:point.clientX,y:point.clientY,sequence:'',points:[{x:point.clientX,y:point.clientY}]};
}

export function sampleStroke(stroke,point) {
 const x=point.clientX,y=point.clientY,last=stroke.points.at(-1);
 if(x!==last.x || y!==last.y)stroke.points.push({x,y});
 const dx=x-stroke.x,dy=y-stroke.y;
 if(Math.hypot(dx,dy)<6 || Math.abs(dx)===Math.abs(dy))return;
 const direction=Math.abs(dx)>Math.abs(dy)?(dx<0?'L':'R'):(dy<0?'U':'D');
 if(!stroke.sequence.endsWith(direction))stroke.sequence+=direction;
 stroke.x=x;stroke.y=y;
}

export function validatePreferences(value) {
 if(!value || typeof value!=='object' || Array.isArray(value) || typeof value.enabled!=='boolean')throw new TypeError('invalid enabled');
 if(!Array.isArray(value.bindings))throw new TypeError('invalid bindings');
 const seen=new Set();
 const bindings=Array.from(value.bindings,binding=>{
  if(!binding || typeof binding!=='object' || Array.isArray(binding))throw new TypeError('invalid binding');
  const sequence=normalizeSequence(binding.sequence);
  if(seen.has(sequence))throw new TypeError('duplicate sequence');
  if(!actions.includes(binding.action))throw new TypeError('invalid action');
  seen.add(sequence);
  return {sequence,action:binding.action};
 });
 return {enabled:value.enabled,bindings};
}

export function createPreferences({appWindow,storage}) {
 const key=appWindow?'theora.gestures.app':'theora.gestures.browser';
 let current={enabled:true,bindings:[{sequence:'L',action:'back'},{sequence:'R',action:'forward'},{sequence:'U',action:'top'},{sequence:'D',action:'bottom'}]},readError=null;
 try {
  const saved=storage().getItem(key);
  if(saved!=null)current=validatePreferences(JSON.parse(saved));
 }catch(error){readError=error;}
 const listeners=new Set();
 const read=()=>({enabled:current.enabled,bindings:current.bindings.map(binding=>({...binding}))});
 return {
  readError,
  read,
  subscribe(listener){listeners.add(listener);},
  apply(value){current=validatePreferences(value);for(const listener of listeners)listener();return read();},
  save(){storage().setItem(key,JSON.stringify(current));}
 };
}
