import * as V from '/static/views.js';
import * as D from '/static/design.js';
import * as T from '/static/table.js';
import * as E from '/static/execution.js';
import * as Th from '/static/theme.js';
import * as G from '/static/gestures.js';
const $ = id => document.getElementById(id);
const state = {runFocus:'',boardView:'status',goalFolds:new Map(),goalTasks:new Map(),detailTab:'log',task:null,goal:null,projectTab:'goals',projectOpen:true,snapshot:null,quotas:[],page:1,usage:'goal',selected:'',after:0,logBusy:false,serial:0,detailSerial:0,logSerial:0,settings:null,settingsNav:false,settingsDirty:false,settingsSerial:0,models:null,modelsBusy:false,newModels:new Set(),windowEdits:new Map(),effortEdits:new Map(),modelsSearch:'',modelsUsedOnly:true,editPanel:null,modelsPaint:false,roleFolds:new Set(),roleEdited:new Set(),roleArrays:new Map(),rolesPaint:false,cacheLoaded:null,cacheReport:null,saveTimer:null,saveBusy:false,saveQueue:new Set(),saveDrafts:new Map(),saveMarks:new Map(),refreshRequest:null,refreshAgain:false,dragging:null,dragged:false,loginPending:null,quota:'codex',quotaError:'',quotaPending:0,writeBusy:false,goalPending:null,enginePending:null,uiRevision:undefined};
V.setProviderSource(() => state.snapshot?.providers || []);
V.setProjectSource(() => state.projects || []);
// A feature registers the names, screens and defaults it owns, so adding one does not change the shared dispatch (§18.4).
const actions=new Map(), screens=[];
function onAction(name, def) {
 if(actions.has(name))throw new Error('action is already registered: '+name);
 actions.set(name, typeof def==='function'?{local:def}:def);
}
function posted(name, def={}) {
 onAction(name,{...def, send:def.send||(button=>post('/'+name.replace('-','/'),{}))});
}
function onScreen(name, def) {
 if(screens.some(item=>item.name===name))throw new Error('screen is already registered: '+name);
 screens.push({name, ...def});
}
function screenByName(name) {return screens.find(item=>item.name===name);}
function matchedScreen(path, query) {return screens.find(item=>item.match?.(path, query));}
