package main

import (
	"strings"
	"testing"
)

// These source boundaries complement, not replace, the temporary browser checks.
func TestConsoleDesignFirstSend(t *testing.T) {
	js, d := navScript(t), mustConsoleAsset(t, "design.js")
	nav := consoleTextSection(t, js, "async function navigate(", "window.addEventListener('popstate'")
	requireConsoleSequence(t, nav, "const move=++state.navigation", "await leaveSettings()", "move!==state.navigation", "if(firstSend && (route!=='/design'", "Number.isSafeInteger(firstSend.chat)", "firstSend.chat<=0", "path!=='/design/'+firstSend.chat", "!firstSend.current()", "const serial=++state.serial", "history.pushState(null,'',path);applyRoute(firstSend);await view(serial,true)")
	apply := consoleTextSection(t, js, "function applyRoute(", "async function leaveSettings(")
	requireConsoleSequence(t, apply, "const continued=firstSend && route==='/design' && location.pathname==='/design/'+firstSend.chat && firstSend.current()", "if(continued)firstSend.adopt()", "route=location.pathname", "home=", "screen=", "if(!continued)$('content').replaceChildren()")
	pop := consoleTextSection(t, js, "window.addEventListener('popstate'", "function consolePath(")
	if strings.Contains(pop, "firstSend") {
		t.Fatal("popstate must end the editing instance")
	}
	requireConsoleText(t, pop, "applyRoute();try{await view(serial,true);}")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "if(accepted)return", "chat=chatID||0", "await post('/design/send',request.payload)", "if(!active())return", "result.status!==200", "accepted={chat:result.chat,turn:result.turn}", "paintSend()", "if(chat)await reload()", "navigate('/design/'+result.chat,{chat:result.chat,current:active,adopt:()=>{chatID=result.chat;}})")
	draw := consoleTextSection(t, d, "async function draw(", "function bindEditor()")
	requireConsoleSequence(t, draw, "await Promise.all", "if(!valid())return", "const sameChat=chatID===id&&!entering", "data=detail", "if(accepted?.chat===id&&detail?.turns.some(t=>t.id===accepted.turn))accepted=null", "if(!sameChat)", "accepted=null;sending=false")
	requireConsoleText(t, d, "button.disabled=sending||!!accepted||stopWaiting()")
	// A failed detail read cannot clear acceptance, ID, text, or create a new POST.
	reads := consoleTextSection(t, draw, "await Promise.all", "if(!valid())return")
	for _, write := range []string{"accepted=", "chatID=", ".value=", "post("} {
		if strings.Contains(reads, write) {
			t.Fatal("detail read mutates before success", write)
		}
	}
	view := consoleTextSection(t, js, "if(screen==='design')", "if (screen==='tasks')")
	requireConsoleText(t, view, "const path=route,id=Number(route.split('/')[2]||0)", "route===path && serial===state.serial")
}

func TestConsoleDesignSendRace(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	bind := consoleTextSection(t, d, "function bindEditor()", "function updateContents(")
	requireConsoleText(t, bind, "editor=e;e.change=0", "['input','compositionstart','compositionend']", "input.addEventListener(type,()=>{e.change++;})")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "if(editor?.composing)return", "e=editor,change=e?.change,text=input?.value||'',chat=chatID||0", "if(!currentEditor(e))return", "const active=()=>currentEditor(e)&&chatID===chat", "const choice=", "const payload={chat,text,mode:", "sending=true;paintSend()", "await adding", "if(!active())return", "payload.attachments=files.map(({name,mime,data})=>({name,mime,data}))", "await post('/design/send',request.payload)", "if(!active())return", "if(result.status!==200){fileError=result.error;paintFiles();return;}", "files=files.filter(f=>!request.files.includes(f));fileError='';paintFiles()", "if(e.change===request.change&&!e.composing){input.value='';resizeText();}", "navigate(", "catch(error){if(currentEditor(e)){fileError=accepted?'메시지는 수용됨 · 저장 상태를 다시 불러오세요':'전송 결과 미확인 · 같은 요청을 재전송하세요';paintFiles();fail(error);}}", "finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}")
	if strings.Count(send, "input.value=") != 1 || strings.Contains(send, "location.pathname") {
		t.Fatal("send uses unconditional clear or URL instead of composer lifetime")
	}
	refusal := consoleTextSection(t, send, "if(result.status!==200)", "accepted={")
	failure := consoleTextSection(t, send, "catch(error)", "finally{")
	for _, part := range []string{refusal, failure} {
		for _, write := range []string{"files=[]", "input.value=", "navigate(", "accepted="} {
			if strings.Contains(part, write) {
				t.Fatal("failure discards edits", write)
			}
		}
	}
}
