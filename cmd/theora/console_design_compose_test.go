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
	requireConsoleText(t, css, ".design-compose{border:1px solid var(--line);border-radius:14px", "#design-text:focus,#design-text:focus-visible{outline:none;box-shadow:none}", ".design-layout button:focus-visible,.design-layout select:focus-visible{outline:2px solid var(--accent);outline-offset:2px}", ".design-compose-tools{display:flex;align-items:center;flex-wrap:wrap", "appearance:none;-webkit-appearance:none;background-image:none;padding:0 4px", "#design-model{width:clamp(80px,24vw,240px)}", "#design-effort{width:auto}")
	if strings.Contains(css, ".design-compose:focus-within") {
		t.Fatal("composer adds a focus highlight")
	}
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
		if strings.Contains(tag, `id="design-send"`) {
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
	requireConsoleSequence(t, queue, "if(sending||data?.chat.goal_id)return", "const chat=chatID,e=editor", "const active=()=>chat===chatID&&currentEditor(e)&&!data?.chat.goal_id", "adding=adding.then(async()=>", "if(!active())return", "files.length>=5", "const a=await readFile(file)", "if(!active())return", "total>10*1048576||text>256*1024", "files.push(a)", "catch(error){if(!active())return;fileError=error.message;}", "paintFiles()")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "await adding", "files.map(({name,mime,data})=>({name,mime,data}))", "post('/design/send',payload)", "if(result.status!==200)", "paintFiles();return;}", "files=[];fileError='';paintFiles()")
	requireConsoleText(t, send, "catch(error){if(currentEditor(e))fail(error);}")
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleSequence(t, draw, "if(!sameChat)", "chatID=id;files=[];fileError=''", "bindEditor()", "paintFiles();resizeText()", "paintModels();loadModels()", "watchReading(root,position)")
	requireConsoleText(t, mustConsoleAsset(t, "console.css"), ".design-file canvas{display:block;flex:none;max-width:96px;max-height:96px}")
	for _, forbidden := range []string{"createObjectURL", "toDataURL", "data:image/"} {
		if strings.Contains(d, forbidden) {
			t.Fatal("preview widens the URL/CSP contract", forbidden)
		}
	}
}
