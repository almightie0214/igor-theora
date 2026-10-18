package main

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Run the embedded module and its connected control handlers with a small DOM.
// The added exports only expose this instance's state to the fixture.
func designModelScript(t *testing.T) string {
	d := mustConsoleAsset(t, "design.js")
	d = strings.Replace(d, "import * as V from '/static/views.js';", "const V={icons:{panel:'panel',clip:'clip',send:'send',square:'square',zap:'zap',x:'x',down:'down'},esc:s=>String(s??'')};", 1)
	d = strings.Replace(d, "return {draw,log,refreshLogs};", `return {draw,chooseModel,paintModels,loadModels,send,
 init(config,detail,last) {
  settings=config;data=detail;chatID=detail.chat.id;accepted=null;sending=false;modelsRequested=false;
  selected=last?last.provider+':'+last.model:'';effort=last?.effort||'';
  tier=last?.service_tier||'';contextTokens=last?.context_tokens||0;
  bindEditor();paintModels();
 },wait(p){adding=p;},files(value){files=value;paintFiles();}};`, 1)
	return designModelDOM + d + `
let catalog,lookupError=false,status=400,posted=[],queued=[],reloads=0;
const config={roles:{designer:[{provider:'codex',model:'three',effort:'high',context_tokens:12345}],reviewer:[{provider:'claude',model:'review',effort:'low'}]},models_shown:[],models:{codex:[],claude:[],xai:[]}};
const levels=['low','medium','high','xhigh','max','ultra'];
const item=(id,n,tiers=[])=>({id,context_tokens:90000,reasoning_efforts:levels.slice(0,n).reverse(),service_tiers:tiers});
catalog={codex:[item('three',3),item('five',5),item('six',6,[{id:'actual-priority',name:'Fast'}]),{id:'unknown',reasoning_efforts:null,service_tiers:null},item('none',0)],claude:[],xai:[]};
const api=create(async()=>{if(lookupError)throw Error('catalog unavailable');return catalog;},async(path,payload)=>{
 posted.push({path,payload});if(status===200)queued.push(structuredClone(payload));return {status,error:'provider rejected selection',chat:7,turn:posted.length};
},async()=>{},error=>{if(!lookupError)throw error;},async()=>{reloads++;},()=>0);
const detail={chat:{id:7,context_model:'codex/three',context_turn:1,context_used:100,context_window:1000},turns:[]};
api.init(config,detail);await api.loadModels();
const node=id=>nodes['design-'+id];
const choose=value=>api.chooseModel('codex:'+value);
const key=value=>node('model-search').onkeydown({key:value,preventDefault(){}});
`
}

func TestConsoleDesignModelControls(t *testing.T) {
	runDesignJS(t, designModelScript(t)+`
for(const [name,n] of [['three',3],['five',5],['six',6]]) {
 choose(name);
 assert.equal(node('reasoning').max,String(n-1));assert.equal(node('reasoning').disabled,false);
 assert.deepEqual([...node('effort-ticks').innerHTML.matchAll(/label="([^"]+)"/g)].map(m=>m[1]),levels.slice(0,n));
 node('reasoning').value=String(n-1);node('reasoning').oninput();
 assert.equal(node('reasoning').getAttribute('aria-valuetext'),levels[n-1]);
 assert.equal(node('effort').value,levels[n-1]);
}
assert.equal(node('fast').disabled,false);node('fast').onclick();
assert.equal(node('model').designModel.service_tier,'actual-priority');
assert.equal(node('effort').value,'ultra','Fast does not change reasoning');
node('fast').onclick();assert.equal(node('model').designModel.service_tier,'default');
assert.equal(node('effort').value,'ultra');
node('fast').onclick();choose('three');
assert.equal(node('fast').disabled,true);assert.ok(node('fast-note').textContent.includes('미지원'));
assert.equal(node('effort').value,'high');assert.ok(node('model-note').textContent.includes('기본값'));
choose('unknown');assert.equal(node('reasoning').disabled,true);assert.equal(node('fast').disabled,true);
assert.ok(node('effort-note').textContent.includes('미확인'));assert.ok(node('fast-note').textContent.includes('미확인'));
assert.equal(node('effort-ticks').innerHTML,'','no invented levels');
choose('none');assert.equal(node('reasoning').disabled,true);assert.ok(!node('effort-note').textContent.includes('미확인'));
// Unknown metadata must not erase previously saved effort, tier, or context.
api.init(config,detail,{provider:'codex',model:'unknown',effort:'ultra',service_tier:'saved-tier',context_tokens:777});
assert.equal(node('effort').value,'ultra');assert.equal(node('model').designModel.service_tier,'saved-tier');
assert.equal(node('model').designModel.context_tokens,777);assert.ok(node('effort-note').textContent.includes('ultra · 지원 미확인'));
assert.ok(node('fast-note').textContent.includes('저장 선택 saved-tier'));
// Even cached metadata is not advertised as confirmed after a failed lookup.
choose('six');assert.equal(node('fast').disabled,false);assert.equal(node('reasoning').disabled,false);
lookupError=true;await api.loadModels();
assert.equal(node('fast').disabled,true);assert.ok(node('fast-note').textContent.includes('미확인'));
lookupError=false;api.init(config,detail);await api.loadModels();
catalog.status={codex:{ok:false}};api.chooseModel('codex:six');
assert.equal(node('reasoning').disabled,true);assert.equal(node('fast').disabled,true);
delete catalog.status;api.paintModels();
// Search, scroll targeting, keyboard choice, close and empty results.
node('model').onclick();assert.equal(node('model-menu').hidden,false);assert.equal(document.activeElement,node('model-search'));
node('model-search').value='six';node('model-search').oninput();
assert.equal(node('model-list').children.length,1);key('Enter');
assert.equal(node('model').value,'codex:six');assert.equal(node('model-menu').hidden,true);assert.equal(document.activeElement,node('model'));
node('model').onclick();key('End');key('ArrowDown');key('Home');
assert.ok(node('model-search').getAttribute('aria-activedescendant'));assert.ok(node('model-list').children.some(o=>o.scrolled));
key('Escape');assert.equal(node('model-menu').hidden,true);
node('model').onclick();node('model-search').value='absent';node('model-search').oninput();key('Enter');
assert.equal(node('model-list').children.length,0);assert.equal(node('model-search').getAttribute('aria-activedescendant'),undefined);
// Confirmed metadata must not silently downgrade an existing stored choice either.
api.init(config,detail,{provider:'codex',model:'six',effort:'future',service_tier:'saved-tier',context_tokens:333});
assert.equal(node('effort').value,'future');assert.equal(node('reasoning').disabled,true);
assert.ok(node('effort-note').textContent.includes('지원 목록에 없음'));
choose('six');assert.equal(node('effort').value,'high');assert.equal(node('model').designModel.service_tier,'default');
assert.ok(node('model-note').textContent.includes('기본값'));
// Default role controls show the effective role and become explicit on change.
api.chooseModel('');assert.equal(node('effort').value,'high');assert.equal(node('model').value,'');
node('reasoning').value='0';node('reasoning').oninput();assert.equal(node('model').value,'codex:three');assert.equal(node('effort').value,'low');
assert.equal(config.roles.designer[0].effort,'high');assert.equal(config.roles.reviewer[0].model,'review');
 config.models_shown=['codex:six'];api.paintModels();node('model').onclick();
 assert.deepEqual(node('model-list').children.map(n=>n.dataset.value),['','codex:six','codex:three','claude:review']);
 config.models_shown=[];
console.log('model controls: 3/5/6 steps, max/ultra, independent actual Fast tier/default, unsupported/unknown, saved selections, lookup failure, search/keyboard/focus OK',process.version,process.platform,process.arch);
`)
}

func TestConsoleDesignModelSnapshot(t *testing.T) {
	runDesignJS(t, designModelScript(t)+`
choose('six');assert.match(node('context').textContent,/다음 요청에서 확인/);node('reasoning').value='5';node('reasoning').oninput();node('fast').onclick();
node('text').value='queued question';status=200;
let finish;api.wait(new Promise(resolve=>{finish=resolve;}));
const waiting=api.send();choose('three');finish();await waiting;
assert.equal(posted.length,1);assert.equal(posted[0].path,'/design/send');
assert.deepEqual(queued[0].model,{provider:'codex',model:'six',effort:'ultra',service_tier:'actual-priority',context_tokens:0},'new choices let admission resolve the window');
assert.equal(node('model').value,'codex:three');assert.equal(node('text').value,'');assert.equal(reloads,1);
choose('five');node('reasoning').value='4';node('reasoning').oninput();
assert.equal(queued[0].model.model,'six');assert.equal(queued[0].model.effort,'ultra');
// A new editing instance may retry after a rejected POST without losing input/settings/files.
api.init(config,detail,{provider:'codex',model:'unknown',effort:'max',service_tier:'saved',context_tokens:222});
node('text').value='keep me';api.files([{name:'a.txt',mime:'text/plain',data:'YQ==',bytes:[97]}]);status=400;
await api.send();assert.equal(posted.length,2);assert.equal(node('text').value,'keep me');
assert.equal(posted[1].payload.model.effort,'max');assert.equal(posted[1].payload.model.service_tier,'saved');
assert.equal(posted[1].payload.model.context_tokens,222);assert.equal(node('effort').value,'max');
assert.ok(node('error').textContent.includes('provider rejected'));assert.equal(node('files').children.length,1);
await api.send();assert.equal(posted.length,3);assert.deepEqual(posted[1].payload,posted[2].payload);
assert.deepEqual(queued[0].model,posted[0].payload.model,'later choices never mutate accepted snapshots');
assert.ok(posted.every(p=>p.path==='/design/send'),'no per-chat settings writes');
console.log('model snapshot: selection captured before attachment await, accepted queue unchanged, refusal keeps text/attachment/model and retry, no config writes OK',process.version,process.platform,process.arch);
`)
}

func TestConsoleDesignModelFastTier(t *testing.T) {
	runDesignJS(t, designModelScript(t)+`
catalog.codex.find(m=>m.id==='six').service_tiers.push({id:'flex',name:'Flex'});
const saved={provider:'codex',model:'six',effort:'ultra',service_tier:'flex',context_tokens:12345};
for(const source of ['turn','role']) {
 config.roles.designer=[{...saved}];posted=[];
 api.init(config,detail,source==='turn'?saved:null);
 assert.equal(node('fast').getAttribute('aria-pressed'),'false',source+' flex is not Fast');
 assert.equal(node('model').designModel.service_tier,'flex');
 assert.ok(node('fast-note').textContent.includes('저장 선택 flex (Fast 아님)'));
 node('text').value='retain tier';await api.send();
 if(source==='turn')assert.equal(posted.at(-1).payload.model.service_tier,'flex');
 else assert.equal(posted.at(-1).payload.model,undefined,'untouched default role stays inherited');
 node('fast').onclick();
 assert.equal(node('fast').getAttribute('aria-pressed'),'true');assert.equal(node('effort').value,'ultra');
 assert.equal(node('model').designModel.context_tokens,0,'edited selection resolves its window at admission');
 await api.send();assert.equal(posted.at(-1).payload.model.service_tier,'actual-priority');
 node('fast').onclick();
 assert.equal(node('fast').getAttribute('aria-pressed'),'false');assert.equal(node('effort').value,'ultra');
 await api.send();assert.equal(posted.at(-1).payload.model.service_tier,'default');
 assert.equal(saved.service_tier,'flex');assert.equal(config.roles.designer[0].service_tier,'flex');
}
console.log('Fast tier: saved turn/role flex is off and explained, preserved until click, on uses actual-priority, off uses default, effort unchanged OK',process.version,process.platform,process.arch);
`)
}

func TestConsoleDesignModelBlankTier(t *testing.T) {
	dir, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": 123456}}, nil
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":{"provider":"codex","model":"chosen","effort":"high","context_tokens":123456}}}`)
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "saved blank tier"}, 200)
	designAnswered(t, s, first.Turn, false)
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"designer":{"provider":"codex","model":"other","effort":"high","context_tokens":777}}}`)
	lookups := 0
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		lookups++
		return consoleModelList{}, errors.New("catalog unavailable")
	}
	saved, err := json.Marshal(map[string]any{"chat": first.Chat, "model": first.Input["model"]})
	if err != nil {
		t.Fatal(err)
	}
	script := designModelScript(t) + `
const saved=` + string(saved) + `;
detail.chat.id=saved.chat;api.init(config,detail,saved.model);
assert.ok(!Object.values(config.roles).flat().some(m=>m.model===saved.model.model));
lookupError=true;await api.loadModels();
assert.equal(node('fast').disabled,true);assert.ok(node('fast-note').textContent.includes('미확인'));
node('text').value='reuse blank tier';await api.send();
console.log(JSON.stringify(posted.at(-1).payload));
`
	payload := designModelRequest(t, script)
	next := postDesignInput(t, h, "/design/send", payload, 200)
	if lookups != 0 || !reflect.DeepEqual(first.Input["model"], next.Input["model"]) {
		t.Fatalf("stored blank tier changed or queried catalog: lookups=%d first=%v next=%v", lookups, first.Input, next.Input)
	}
	t.Log("accepted by HTTP/store with identical saved model, no current catalog lookup")
}

// Consume send's actual serialized payload at the HTTP boundary, not a rebuilt model.
func designModelRequest(t *testing.T, script string) map[string]any {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--input-type=module")
	cmd.Stdin = strings.NewReader(script)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Node snapshot failed: %v\n%s", err, output)
	}
	var payload map[string]any
	if err := json.Unmarshal(output, &payload); err != nil {
		t.Fatalf("decode JS request: %v\n%s", err, output)
	}
	t.Logf("JS request %s", output)
	return payload
}

func TestConsoleDesignModelWindow(t *testing.T) {
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	window := 200000
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{IDs: []string{"chosen"}, Catalog: map[string]int{"chosen": window}}, nil
	}
	writeTestFile(t, filepath.Join(c.project, ".theora", "config", "theora.json"), `{"roles":{"designer":{"provider":"codex","model":"other","effort":"high","context_tokens":777},"reviewer":{"provider":"codex","model":"chosen","effort":"high","context_tokens":90000}}}`)
	script := designModelScript(t) + `
config.roles.reviewer=[{provider:'codex',model:'chosen',effort:'high',context_tokens:90000}];
catalog.codex.push({...item('chosen',3),context_tokens:200000});
detail.chat.id=0;api.init(config,detail);await api.loadModels();choose('chosen');
node('text').value='new model window';await api.send();
console.log(JSON.stringify(posted.at(-1).payload));
`
	first := postDesignInput(t, h, "/design/send", designModelRequest(t, script), 200)
	if first.Input["model"].(map[string]any)["context_tokens"] != float64(200000) {
		t.Fatal("other role window overrode catalog", first)
	}
	designAnswered(t, s, first.Turn, false)
	window = 300000
	if _, err := c.queryModels(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	saved, err := json.Marshal(map[string]any{"chat": first.Chat, "model": first.Input["model"]})
	if err != nil {
		t.Fatal(err)
	}
	script = designModelScript(t) + `
const saved=` + string(saved) + `;
config.roles.reviewer=[{provider:'codex',model:'chosen',effort:'high',context_tokens:90000}];
catalog.codex.push({...item('chosen',3),context_tokens:300000});
detail.chat.id=saved.chat;api.init(config,detail,saved.model);await api.loadModels();
node('text').value='keep stored window';await api.send();
console.log(JSON.stringify(posted.at(-1).payload));
`
	next := postDesignInput(t, h, "/design/send", designModelRequest(t, script), 200)
	if !reflect.DeepEqual(first.Input["model"], next.Input["model"]) {
		t.Fatal("catalog refresh changed stored window", first, next)
	}
	t.Log("HTTP/store: new choice resolves catalog 200000 instead of reviewer 90000; unchanged saved window stays 200000 despite catalog 300000")
}

const designModelDOM = `import assert from 'node:assert/strict';
class Element {
 constructor(id=''){this.id=id;this.value='';this.hidden=false;this.disabled=false;this.isConnected=true;this.children=[];this.attrs={};this.style={setProperty(k,v){this[k]=v;}};this.scrollHeight=28;this.dataset={};this.listeners={};this._html='';this.classList={toggle(){}};}
 set innerHTML(value){
  this._html=value;this.children=[];
  for(const match of value.matchAll(/<button ([^>]*role="option"[^>]*)>/g)) {
   const child=new Element();for(const a of match[1].matchAll(/([\w-]+)="([^"]*)"/g)){child.attrs[a[1]]=a[2];if(a[1]==='id')child.id=a[2];if(a[1]==='data-value')child.dataset.value=a[2];}
   child.parentElement=this;this.children.push(child);
  }
  for(const match of value.matchAll(/<span class="design-file"/g))this.children.push(new Element());
 }
 get innerHTML(){return this._html;}
 setAttribute(k,v){this.attrs[k]=String(v);}getAttribute(k){return this.attrs[k];}removeAttribute(k){delete this.attrs[k];}
 addEventListener(k,fn){(this.listeners[k]??=[]).push(fn);}
 querySelectorAll(query){if(query==='[role=option]')return this.children.filter(c=>c.attrs.role==='option');return [];}
 focus(){document.activeElement=this;}scrollIntoView(){this.scrolled=true;}
 contains(node){return node===this||node?.parentElement===this;}
}
const nodes={};
for(const id of ['context','tools','timing','queue-mode','steer-mode','fast-state','stop','delivery-note','edit-cancel','text','send','attach','file-input','files','error','model','model-menu','model-search','model-list','effort','reasoning','effort-ticks','effort-note','fast','fast-note','model-note'])nodes['design-'+id]=new Element('design-'+id);
nodes['design-model-menu'].hidden=true;nodes['design-model'].parentElement=new Element('picker');
globalThis.document={getElementById:id=>nodes[id]||null,querySelector:()=>null,querySelectorAll:()=>[],activeElement:null};
globalThis.localStorage={getItem(){return null;}};
`

func TestConsoleDesignModelReentry(t *testing.T) {
	script := strings.Replace(designStreamScript(t), "if(path==='/api/settings/models')return config.models;", "if(path==='/api/settings/models'){lookups++;return lookups===1?oldCatalog:newCatalog;}", 1)
	runDesignJS(t, "let lookups=0,release;const oldCatalog=new Promise(r=>release=r),newCatalog={codex:[{id:'fresh',reasoning_efforts:[]}],claude:[],xai:[]};\n"+script+`
 detail.turns.at(-1).model={provider:'codex',model:'actual',effort:'high'};await draw();assert.equal(lookups,1);
 const node=id=>document.getElementById('design-'+id);
 node('model').onclick();node('model-list').querySelectorAll('[role=option]').find(n=>n.dataset.value==='codex:actual').onclick();
 root.replaceChildren();await draw();await tick();assert.equal(lookups,2);assert.equal(node('model').value,'codex:actual','reentry retains explicit last turn/default choice');
 release({codex:[{id:'stale',reasoning_efforts:[]}],claude:[],xai:[]});await tick();node('model').onclick();
 assert.ok(node('model-list').querySelectorAll('[role=option]').some(n=>n.dataset.value==='codex:fresh'));
 assert.equal(node('model-list').querySelectorAll('[role=option]').some(n=>n.dataset.value==='codex:stale'),false);
 console.log('PASS reentry fetches catalog again, explicit choice retained and late old lookup ignored');
 }`)
}
