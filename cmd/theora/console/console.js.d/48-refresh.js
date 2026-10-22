Object.assign(state,{signalAgain:false});
async function refresh(reloadSettings=false) {
 // Carry a write's refresh obligation across newer SSE/snapshot requests.
 // Only an applied settings response clears it, never a discarded response.
 if(reloadSettings){state.settingsDirty=true;state.settingsSerial++;}
 if(state.refreshRequest){state.refreshAgain=true;return state.refreshRequest;}
 state.refreshRequest=refreshRounds();
 try{await state.refreshRequest;}finally{state.refreshRequest=null;}
}
async function refreshRounds() {
 do {
  state.refreshAgain=false;state.signalAgain=false;
  await refreshOnce();
  if(state.signalAgain && !document.hidden)state.refreshAgain=true;
 }while(state.refreshAgain);
}
function snapshotStatus(busy=false) {
 let node=$('snapshot-status');
 if(!node){node=document.createElement('span');node.id='snapshot-status';$('toolbar-more').before(node);}
 node.innerHTML=(busy?`<span class="refreshing" aria-label="새로고침 중">${V.icons.spinner}</span>`:'')+(state.snapshotError?V.stale(state.snapshotAt,state.snapshotError):'');
}
async function refreshOnce() {
 if(!state.snapshot)return;
 const serial=state.serial;
 snapshotStatus(true);
 try {paintPush();await readPanels(null,true);if(serial===state.serial)closeToast('refresh');}
 catch(error){if(serial===state.serial)fail(error,'refresh');}
 finally{if(serial===state.serial)snapshotStatus();}
}
