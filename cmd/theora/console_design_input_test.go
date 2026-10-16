package main

import (
	"strings"
	"testing"
)

// Served-source checks pin the mutation boundaries, not actual DOM/IME behavior.
func TestConsoleDesignInputDOM(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	draw := consoleTextSection(t, d, "async function draw(", "function bindEditor()")
	requireConsoleSequence(t, draw, "await Promise.all", "if(!valid())return", "const sameChat=chatID===id&&!entering", "captureReading($('design-thread'))", "if(!sameChat) {\n   readingClose();editor=null;", "root.innerHTML=", "bindEditor()", "}else if(data?.chat.goal_id&&editor)", "editor=null;put(root.querySelector('.design-input'),inputPanel(data.chat))", "updateContents(root,list,id,engine,valid,position,sameChat)")
	if strings.Count(draw, "root.innerHTML=") != 1 || strings.Count(draw, "bindEditor();") != 1 {
		t.Fatal("creation must be restricted to the new editing instance")
	}
	update := consoleTextSection(t, d, "function updateContents(", "function mountProgress(")
	requireConsoleSequence(t, update, "const content=thread(data,engine)", "put(listNode,chatList(list.chats,id))", "put(root.querySelector('.design-heading'),content.heading)", "put(root.querySelector('.design-messages'),content.messages)", "put(draftNode,draftPanel(data,tab))", "mountProgress(root,engine,valid)", "node.scrollTop=top", "if(sameChat){reading=position;applyReading();}else watchReading(root,position)")
	for _, text := range []string{".value=", ".focus(", "setSelectionRange", "selectionStart=", "selectionEnd="} {
		if strings.Contains(draw, text) || strings.Contains(update, text) {
			t.Fatalf("refresh restores editing state: %s", text)
		}
	}
	for _, text := range []string{"removeChild", "appendChild", "replaceWith", "root.innerHTML", ".design-conversation').innerHTML", "#design-thread').innerHTML", ".design-input", "bindEditor", "readingClose()", "paintFiles()", "resizeText()"} {
		if strings.Contains(update, text) {
			t.Fatalf("refresh touches editing DOM/lifetime: %s", text)
		}
	}
	put := consoleTextSection(t, d, "function put(", "function applyReading()")
	requireConsoleSequence(t, put, "if(node.designHTML===html)return", "node.innerHTML=html;node.designHTML=html")
	models := consoleTextSection(t, d, "function paintModels()", "async function loadModels()")
	requireConsoleText(t, models, "select.value=selected;select.textContent=", "paintEffort();paintContext()", "range.disabled=!levels.length||index<0", "put($('design-effort-ticks'),levels.map")
	mount := consoleTextSection(t, d, "function mountProgress(", "function elapsed(")
	requireConsoleSequence(t, mount, "let slot=root.querySelector", "let p=progress.get(t.id)", "if(!slot&&!p?.node.isConnected)", "if(!slot&&p.runID!==t.run_id)slot=p.node", "if(!p||p.runID!==t.run_id)", "p.turn=t;if(slot)slot.replaceWith(p.node)", "if(pending||p.final||(!p.loaded&&p.runID))loadProgress(t.id,p)")
}

func TestConsoleDesignComposition(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	bind := consoleTextSection(t, d, "function bindEditor()", "function updateContents(")
	requireConsoleSequence(t, bind, "const input=$('design-text');if(!input)return", "const e={input,composing:false,retry:null,editing:null};editor=e", "input.addEventListener('compositionstart',()=>{e.composing=true;})", "input.addEventListener('compositionend',()=>{e.composing=false;resizeText();})", "input.onkeydown=event=>", "if(event.isComposing||e.composing)return", "event.key==='Enter'&&(event.ctrlKey||!event.shiftKey)", "event.preventDefault();send()")
	requireConsoleText(t, bind, "input.oninput=resizeText", "onclick=()=>pendingTurn()&&!hasDraft()&&!editor?.retry&&!editor?.editing?stop():send()", "queueFiles(images)")
	if strings.Count(d, "input.addEventListener('compositionstart'") != 1 || strings.Count(d, "input.addEventListener('compositionend'") != 1 || strings.Contains(bind, "setTimeout") {
		t.Fatal("composition events are duplicated or queue a later send")
	}
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "if(editor?.composing)return", "if(sending || stopWaiting()", "const input=", "const payload=", "post('/design/send',request.payload)")
	state := consoleTextSection(t, d, "const currentEditor=", "function put(")
	requireConsoleText(t, state, "editor===e", "e.input.isConnected", "$('design-text')===e.input")
	queue := consoleTextSection(t, d, "function queueFiles(", "async function readFile(")
	requireConsoleSequence(t, queue, "const e=editor,key=e.composeKey??(chatID||0)", "pendingFiles.get(key)", "const visible=()=>currentEditor(editor)", "adding=adding.then", "if(visible())fileError=''", "for(const file of incoming)", "const a=await readFile(file)", "if(editing&&!currentEditor(e))continue", "if(visible()){draft.text=editor.input.value", "draft.files=next", "if(visible()){files=next", "else if(!editing)", "composeTask", "catch(error){if(visible()){fileError=error.message;paintFiles();}}")
	if strings.Count(queue, "if(visible())") != 4 || strings.Contains(queue, "if(!active())return") {
		t.Fatal("file preparation must guard visible updates without dropping the departed chat's draft")
	}
}
