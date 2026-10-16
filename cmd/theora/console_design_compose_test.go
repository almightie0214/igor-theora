package main

import (
	"regexp"
	"strings"
	"testing"
)

// These served-source contracts do not substitute for browser layout/pixel checks.
func TestConsoleDesignComposer(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	compose := consoleTextSection(t, d, "function composer()", "function chatBadge(")
	roots := consoleComposeRoots(t, compose)
	if len(roots) != 2 || !strings.Contains(roots[0], `class="design-compose"`) || !strings.Contains(roots[1], `class="design-compose-tools"`) {
		t.Fatal("tools must be the next root sibling", roots)
	}
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".design-compose{border:1px solid var(--line);border-radius:8px", "#design-text:focus-visible{outline:2px solid var(--accent);outline-offset:2px}", ".design-layout button:focus-visible,.design-layout select:focus-visible{outline:2px solid var(--accent);outline-offset:2px}", ".design-compose-tools{display:flex;align-items:center;flex-wrap:wrap", "appearance:none;-webkit-appearance:none;background-image:none;padding:0 4px", "#design-model{width:clamp(80px,24vw,240px)}", "#design-effort{width:auto}")
	if strings.Contains(css, ".design-compose:focus-within") {
		t.Fatal("composer adds a focus highlight")
	}
}

func TestConsoleDesignComposerLayout(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	compose := consoleTextSection(t, d, "function composer()", "function chatBadge(")
	consoleComposeRoots(t, compose)
	requireConsoleSequence(t, compose, `id="design-attach"`, `id="design-text"`, `id="design-send" class="icon-btn btn-accent" aria-label="보내기 (Ctrl+Enter)" hidden`, `class="design-compose-tools"`, `class="design-model-tools"`)
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".design-compose-entry{display:flex;align-items:flex-end", "min-height:28px;line-height:26px;padding:1px 0;margin:0", "#design-attach{flex:none;width:28px;height:28px;padding:0;align-self:flex-end", "height:28px;padding:0;flex:none;align-self:flex-end;margin-bottom:0", "#design-send[hidden]{display:none}", "max-width:772px", ".design-input{flex:none;padding:0 32px 17px}", ".design-input{padding:0 18px 13px}")
	bind := consoleTextSection(t, d, "function bindEditor()", "function updateContents(")
	requireConsoleText(t, bind, "input.oninput=resizeText", "compositionend',()=>{e.composing=false;resizeText();}", "paintFiles();resizeText()")
	requireConsoleText(t, consoleTextSection(t, d, "function resizeText()", "function paintModels("), "paintSend()")
	requireConsoleText(t, consoleTextSection(t, d, "function paintFiles()", "function queueFiles("), "resizeText()")
	state := consoleTextSection(t, d, "const pendingTurn=", "async function stop()")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	runDesignJS(t, `import assert from 'node:assert/strict';
const V={icons:{square:'square',send:'send'}},button={classList:{toggle(){}},setAttribute(k,v){this[k]=v;}},input={value:'',isConnected:true};
const nodes={'design-send':button,'design-text':input,'design-model':{value:''},'design-effort':{value:'high'}};
const $=id=>nodes[id],icon=s=>s,put=(n,s)=>{n.html=s;};
let data={chat:{id:1},turns:[]},sending=false,accepted=null,stopping=false,stopTarget=null,files=[],fileError='',chatID=1;
const editor={input,change:0,composing:false},currentEditor=e=>e===editor;
 const document={querySelector:()=>null,querySelectorAll:()=>[]},paintQueue=()=>{};
let adding=Promise.resolve(),requests=[],status=400;
const post=async(path,payload)=>{requests.push({path,payload});return {status,error:'test rejection',chat:1,turn:9};};
const paintFiles=()=>paintSend(),resizeText=()=>paintSend(),reload=async()=>{},navigate=async()=>{},fail=e=>{throw e;};
`+consoleTextSection(t, d, "const pendingFiles", "const progress=new Map()")+state+send+`
for(const value of ['', '  \n\t', 'message']) {
 input.value=value;paintSend();assert.equal(button.hidden,!value.trim(),'conditional send '+JSON.stringify(value));
}
input.value=' ';files=[{name:'only.txt',mime:'text/plain',data:'YQ=='}];paintSend();assert.equal(button.hidden,false);
await send();assert.equal(requests.length,1);assert.equal(requests[0].payload.text,' ');
assert.deepEqual(requests[0].payload.attachments,[{name:'only.txt',mime:'text/plain',data:'YQ=='}]);
assert.equal(files.length,1,'failure keeps attachment');assert.equal(input.value,' ','failure keeps input');assert.equal(button.hidden,false);
files=[];paintSend();assert.equal(button.hidden,true,'remove last attachment');
await send();assert.equal(requests.length,1,'empty does not POST');assert.equal(sending,false);
// A click during file processing waits and consumes the resulting attachment.
let finish;adding=new Promise(resolve=>{finish=()=>{files=[{name:'wait.txt',mime:'text/plain',data:'Yg=='}];resolve();};});
input.value='';const waiting=send();assert.equal(button.disabled,true);finish();await waiting;
assert.equal(requests.length,2);assert.equal(requests[1].payload.text,'');assert.equal(requests[1].payload.attachments[0].name,'wait.txt');
data.turns=[{id:8,answer:'',error:''}];files=[];paintSend();assert.equal(button.hidden,false);assert.equal(button['aria-label'],'생성 정지');
data.chat.stopping=true;paintSend();assert.equal(button.hidden,false);assert.equal(button.disabled,true);assert.equal(button['aria-label'],'생성 정리 중');
data.chat.stopping=false;data.turns=[];status=200;adding=Promise.resolve();input.value='done';await send();assert.equal(input.value,'');assert.equal(files.length,0);assert.equal(button.disabled,true,'accepted snapshot waits for readback');
console.log('composer: empty/whitespace/text/attachment visibility, attachment-only and delayed POST, refusal retention, stop/cleanup, acceptance OK',process.version,process.platform,process.arch);
`)
}

// Walk actual opening/closing tags rather than inferring parentage from id order.
func consoleComposeRoots(t *testing.T, compose string) []string {
	tags := regexp.MustCompile(`</?(div|button|textarea|select)\b[^>]*>`).FindAllString(compose, -1)
	var stack []string
	var roots []string
	for _, tag := range tags {
		if strings.HasPrefix(tag, "</") {
			if len(stack) == 0 {
				t.Fatal("unbalanced composer", tag)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) == 0 {
			roots = append(roots, tag)
		}
		if strings.Contains(tag, `class="design-compose-tools"`) && len(stack) != 0 {
			t.Fatal("tools are inside a bordered ancestor", stack)
		}
		if strings.Contains(tag, `id="design-send"`) || strings.Contains(tag, `id="design-attach"`) {
			if len(stack) != 2 || !strings.Contains(stack[0], `class="design-compose"`) || !strings.Contains(stack[1], `class="design-compose-entry"`) {
				t.Fatal("send is outside entry/compose", stack)
			}
		}
		stack = append(stack, tag)
	}
	if len(stack) != 0 {
		t.Fatal("unclosed composer tags", stack)
	}
	return roots
}

func TestConsoleDesignPreview(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	read := consoleTextSection(t, d, "async function readFile(", "async function imagePreview(")
	requireConsoleSequence(t, read, "blob=await new Promise", "finally{image.close();}", "const bytes=new Uint8Array(await blob.arrayBuffer())", "new TextDecoder('utf-8',{fatal:true})", "const preview=mime.startsWith('image/')?await imagePreview(bytes,mime,file.name):null", "return {name:file.name,mime,bytes,data:btoa(binary),preview}")
	preview := consoleTextSection(t, d, "async function imagePreview(", "const pendingTurn=")
	requireConsoleSequence(t, preview, "createImageBitmap(new Blob([bytes],{type:mime}))", "try {", "document.createElement('canvas')", "96/Math.max(image.width,image.height)", "preview.setAttribute('role','img')", "preview.setAttribute('aria-label',name)", "preview.getContext('2d')", "if(!context)throw Error", "context.drawImage(image,0,0,preview.width,preview.height)", "return preview", "finally{image.close();}")
	paint := consoleTextSection(t, d, "function paintFiles(", "function queueFiles(")
	requireConsoleText(t, paint, "changeReading", "files[i].preview)chip.prepend(files[i].preview)", "if(sending)return;files.splice", "$('design-error').textContent=fileError")
	if strings.Contains(paint, "createImageBitmap") {
		t.Fatal("paint asynchronously decodes images")
	}
	queue := consoleTextSection(t, d, "function queueFiles(", "async function readFile(")
	requireConsoleSequence(t, queue, "if(sending||data?.chat.goal_id)return", "const e=editor,key=e.composeKey??(chatID||0)", "pendingFiles.get(key)", "const visible=()=>currentEditor(editor)", "adding=adding.then(async()=>", "const a=await readFile(file)", "draft.files.length>=5", "total>10*1048576||text>256*1024", "draft.files=next", "if(visible()){files=next", "saveCompose()", "else if(!editing)", "composeTask", "catch(error){if(visible()){fileError=error.message;paintFiles();}}")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "await adding", "files.map(({name,mime,data})=>({name,mime,data}))", "post('/design/send',request.payload)", "if(result.status!==200)", "paintFiles();return;}", "files=files.filter(f=>!request.files.includes(f));fileError='';paintFiles()")
	requireConsoleText(t, send, "catch(error){if(currentEditor(e)){fileError=accepted?'메시지는 수용됨 · 저장 상태를 다시 불러오세요':'전송 결과 미확인 · 같은 요청을 재전송하세요';paintFiles();fail(error);}}")
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleSequence(t, draw, "if(!sameChat)", "chatID=id;files=[];fileError=''", "bindEditor()", "paintFiles();resizeText()", "paintModels();loadModels()", "watchReading(root,position)")
	requireConsoleText(t, mustConsoleAsset(t, "console.css"), ".design-file canvas{display:block;flex:none;max-width:96px;max-height:96px}")
	for _, forbidden := range []string{"createObjectURL", "toDataURL", "data:image/"} {
		if strings.Contains(d, forbidden) {
			t.Fatal("preview widens the URL/CSP contract", forbidden)
		}
	}
}
