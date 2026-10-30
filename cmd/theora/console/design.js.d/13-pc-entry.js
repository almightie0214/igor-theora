 function pcContents(root) {
  let text='';const entries=new Map();
  const block=node=>/^(DIV|P)$/.test(node.nodeName);
  const visit=node=>{
   const start=text.length;
   if(node.nodeType===3){text+=node.data;entries.set(node,{start});return;}
   const children=[...node.childNodes],edges=[start];
   for(let i=0;i<children.length;i++){
    const child=children[i],previous=children[i-1];
    // Native Enter creates blocks; inline display wrappers never add source characters.
    if(i&&(block(child)||block(previous))&&previous.nodeName!=='BR')text+='\n';
    if(child.nodeName==='BR'){
     entries.set(child,{start:text.length,edges:[text.length]});
     // A terminal BR in the editable or a native block is its empty-line caret placeholder.
     if(i<children.length-1||node!==root&&!block(node))text+='\n';
    }else visit(child);
    edges.push(text.length);
   }
   entries.set(node,{start,edges});
  };
  visit(root);
  return {text,offset(node,index){
   const entry=entries.get(node);if(!entry)return null;
   return entry.edges?entry.edges[Math.min(index,entry.edges.length-1)]:entry.start+Math.min(index,node.data.length);
  },point(offset){
   offset=Math.max(0,Math.min(offset,text.length));
   for(const [node,entry] of entries)if(node.nodeType===3&&offset>=entry.start&&offset<=entry.start+node.data.length)return [node,offset-entry.start];
   for(const [node,entry] of entries)if(entry.edges&&node.nodeName!=='BR'){const index=entry.edges.indexOf(offset);if(index>=0)return [node,index];}
   return [root,root.childNodes.length];
  }};
 }
 function pcSelection(e,contents=pcContents(e.pc)) {
  const selection=document.getSelection();
  const anchor=contents.offset(selection?.anchorNode,selection?.anchorOffset||0),focus=contents.offset(selection?.focusNode,selection?.focusOffset||0);
  if(anchor===null||focus===null)return null;
  return {start:Math.min(anchor,focus),end:Math.max(anchor,focus),direction:anchor>focus?'backward':'forward'};
 }
 function placePCSelection(e,start,end,direction) {
  const contents=pcContents(e.pc),a=contents.point(direction==='backward'?end:start),b=contents.point(direction==='backward'?start:end);
  document.getSelection()?.setBaseAndExtent(...a,...b);
 }
 function activeEntry(e=editor) {return e?.pcMode?e.pc:e?.input;}
 function focusEntry(e=editor) {
  if(!currentEditor(e))return;
  const surface=activeEntry(e),changed=document.activeElement!==surface;
  surface.focus({preventScroll:true});
  if(changed&&e.pcMode&&!e.input.disabled)placePCSelection(e,e.input.selectionStart,e.input.selectionEnd,e.input.selectionDirection);
 }
 function readPCInput(e) {
  if(!currentEditor(e)||!e.pcMode||e.input.disabled)return;
  const contents=pcContents(e.pc),selection=pcSelection(e,contents);
  e.input.value=contents.text;
  if(selection)e.input.setSelectionRange(selection.start,selection.end,selection.direction);
 }
 function syncPCEntry(e=editor) {
  if(!currentEditor(e)||!e.pc||e.composing)return;
  const pc=modelPC(),focused=document.activeElement===activeEntry(e);
  const selection=e.pcMode?pcSelection(e):{start:e.input.selectionStart,end:e.input.selectionEnd,direction:e.input.selectionDirection};
  if(pcContents(e.pc).text!==e.input.value){
   const scroll=e.pc.scrollTop;e.pc.textContent=e.input.value;e.pc.scrollTop=scroll;
   if(e.pcMode&&focused&&selection)placePCSelection(e,selection.start,selection.end,selection.direction);
  }
  if(e.pcMode===pc)return;
  e.pcMode=pc;
  for(const [node,shown] of [[e.pc,pc],[e.input,!pc]]){
   node.hidden=!shown;node.inert=!shown;node.setAttribute('aria-hidden',String(!shown));node.tabIndex=shown?0:-1;
  }
  if(selection)e.input.setSelectionRange(selection.start,selection.end,selection.direction);
  if(focused)focusEntry(e);
 }
 function paintPCEntry() {
  const e=editor;if(!currentEditor(e)||!e.pc)return;
  const locked=e.input.disabled,reason=e.input.placeholder;
  for(const [name,value] of [['contenteditable',locked?'false':'plaintext-only'],['aria-disabled',String(locked)],['aria-description',reason],['data-placeholder',reason]])if(e.pc.getAttribute(name)!==value)e.pc.setAttribute(name,value);
 }
 function bindPCEntry(e) {
  e.pc=$('design-pc-text');e.pcMode=false;
  e.pc.onbeforeinput=event=>{if(!currentEditor(e)||!e.pcMode||e.input.disabled)event.preventDefault();};
  syncPCEntry(e);
 }
