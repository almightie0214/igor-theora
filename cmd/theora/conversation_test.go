package main_test

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestConsoleConversationAPI(t *testing.T) {
	t.Parallel()
	c := startConsole(t)
	repo := testdir.New(t)
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	makeBody := func(text, mime, data string) string {
		body := map[string]any{"repo": repo, "text": text, "model": map[string]string{"provider": "codex", "model": "m1", "effort": "high"}}
		if mime != "" {
			body["images"] = []map[string]string{{"mime": mime, "data": data}}
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	c.check("POST", "/api/conversations", `{"repo":"","text":"x"}`, "", nil, 400)
	c.checkModelsAndFolders(repo)
	missing, _ := json.Marshal(map[string]string{"repo": filepath.Join(repo, "없는 폴더"), "text": "x"})
	c.check("POST", "/api/conversations", string(missing), "", nil, 400)
	c.check("POST", "/api/conversations", makeBody("", "", ""), "", nil, 400)
	c.check("POST", "/api/conversations", makeBody("x", "image/png", "bm90LXBuZw=="), "", nil, 400)
	const image = "R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="
	sse := c.request("GET", "/api/events", "", "", nil)
	defer sse.Body.Close()
	events := bufio.NewReader(sse.Body)
	if f := readFrame(t, events); f.Kind != "ready" {
		t.Fatal(f)
	}
	var created store.Conversation
	body := c.check("POST", "/api/conversations", makeBody("첫 말\n원문", "image/gif", image), "", nil, 200)
	if err := json.Unmarshal([]byte(body), &created); err != nil || created.ID != "C-1" || created.Title != "첫 말" {
		t.Fatal(body, err)
	}
	for {
		f := readFrame(t, events)
		if f.Kind == "status" && strings.Contains(f.Data, "역할 설정 없음") {
			if f.ID == 0 || !strings.Contains(f.Data, `"conversation":"C-1"`) {
				t.Fatal(f)
			}
			break
		}
	}
	branch := c.check("GET", "/api/projects/branch?repo="+url.QueryEscape(repo), "", "", nil, 200)
	if !strings.Contains(branch, `"branch":"main"`) {
		t.Fatal(branch)
	}
	c.check("PUT", "/api/conversations/mode", `{"mode":"edit"}`, "", nil, 200)
	c.checkConversationView(repo, created.ID, image)
	// Task origins are words the assistant received; this conversation has no provider.
	if _, err := c.db.TakeWords(created.ID, true); err != nil {
		t.Fatal(err)
	}
	c.checkRulesAndWithdrawal(created.ID, repo)

	// Role settings that cannot be read refuse a new conversation with their own cause.
	home, profile := testdir.Home(t)
	writeFile(t, filepath.Join(home, "config", "theora.json"), `{"roles":`)
	broken := startHomeConsole(t, home, profile)
	if out := broken.check("POST", "/api/conversations", makeBody("말", "", ""), "", nil, 500); !strings.Contains(out, "unexpected end of JSON input") {
		t.Fatal(out)
	}

	// A console with a missing worker shows which executable failed to start.
	noWorker, project, _ := newConversationServer(t, newChatModel(t).client, filepath.Join(testdir.New(t), "theora"))
	id := noWorker.chatCreate(project, "auto", "시작")
	if v := noWorker.chatWait(id, "error"); !strings.Contains(v.Error, "theora-worker") {
		t.Fatalf("missing worker diagnostic: %q", v.Error)
	}
}

func (c *consoleTest) checkModelsAndFolders(repo string) {
	t := c.t
	t.Helper()
	// Without roles.assistant a conversation needs a chosen model.
	c.check("POST", "/api/conversations", `{"repo":`+strconv.Quote(repo)+`,"text":"x"}`, "", nil, 400)
	if models := c.check("GET", "/api/conversations/models", "", "", nil, 200); strings.TrimSpace(models) != `{"default":null,"models":[]}` {
		t.Fatal(models)
	}
	var folders conversation.FolderList
	c.getJSON("/api/folders?path="+url.QueryEscape(filepath.Dir(repo)), &folders)
	if !slices.Contains(folders.Folders, conversation.Folder{Name: filepath.Base(repo), Path: repo, Git: true}) {
		t.Fatal(folders)
	}
	c.check("GET", "/api/folders?path=relative", "", "", nil, 400)
	// One level: folders only, Git ones marked, hidden ones and files left out.
	dir := testdir.New(t)
	for _, sub := range []string{"Repo/.git", "repo2/.git", "plain/deep", ".hidden"} {
		writeFile(t, filepath.Join(dir, sub, "x"), "")
	}
	writeFile(t, filepath.Join(dir, "file.txt"), "")
	folders = conversation.FolderList{} // decoding reuses elements, and a false Git is left out of the JSON
	c.getJSON("/api/folders?path="+url.QueryEscape(dir), &folders)
	want := []conversation.Folder{{Name: "plain", Path: filepath.Join(dir, "plain")}, {Name: "Repo", Path: filepath.Join(dir, "Repo"), Git: true}, {Name: "repo2", Path: filepath.Join(dir, "repo2"), Git: true}}
	if !slices.Equal(folders.Folders, want) || folders.Parent != filepath.Dir(dir) || folders.Git {
		t.Fatalf("%+v", folders)
	}
	secrets, err := config.SecretsDir(c.profile)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(secrets, "x"), "")
	c.check("GET", "/api/folders?path="+url.QueryEscape(secrets), "", "", nil, 400)
	if c.getJSON("/api/folders", &folders); len(folders.Folders) == 0 {
		t.Fatal("no roots")
	}
}

func (c *consoleTest) checkConversationView(repo, id, image string) {
	t := c.t
	t.Helper()
	path := "/api/conversations/" + id
	var list []store.Conversation
	c.getJSON("/api/conversations?project="+url.QueryEscape(repo), &list)
	if len(list) != 1 || list[0].Status != "error" || list[0].Usage != (store.UsageTotals{}) {
		t.Fatal(list)
	}
	c.getJSON("/api/conversations?project="+url.QueryEscape(filepath.Join(repo, "other")), &list)
	if len(list) != 0 {
		t.Fatal(list)
	}
	// Without a provider the first word is never delivered, so it waits.
	var view conversation.View
	c.getJSON(path+"?limit=1", &view)
	if len(view.Items) != 0 || len(view.Waiting) != 1 || view.Waiting[0].Body != "첫 말\n원문" || len(view.Waiting[0].Images) != 1 {
		t.Fatal(view)
	}
	want, _ := base64.StdEncoding.DecodeString(image)
	img := c.check("GET", path+"/images/"+view.Waiting[0].Images[0], "", "", nil, 200)
	if !bytes.Equal([]byte(img), want) {
		t.Fatalf("이미지 내용 %x", img)
	}
	c.changeConversation(path)
}

func (c *consoleTest) changeConversation(path string) {
	t := c.t
	t.Helper()
	c.check("PUT", path+"/mode", `{"mode":"edit"}`, "", map[string]string{"Origin": "https://elsewhere.invalid"}, 403)
	c.check("PUT", path+"/mode", `{"mode":"edit"}`, "", nil, 200)
	c.check("PUT", path+"/model", `{"provider":"claude"}`, "", nil, 400)
	c.check("PUT", path+"/model", `{"provider":"claude","model":"m2","effort":"low"}`, "", nil, 200)
	c.check("PUT", path+"/todos", `{"items":[{"body":"확인","status":"done","source_seq":1}]}`, "", nil, 200)
	c.check("POST", path+"/messages", `{"text":"둘째 말"}`, "", nil, 200)
	c.check("POST", path+"/seen", "", "", nil, 200)
	c.check("POST", path+"/interrupt", "", "", nil, 200)
	var view conversation.View
	c.getJSON(path+"?limit=1", &view)
	if view.Mode != "edit" || view.Model.Model != "m2" || len(view.Todos) != 1 || view.Todos[0].Status != "done" || len(view.Waiting) != 2 || view.Waiting[1].Body != "둘째 말" {
		t.Fatal(view)
	}
	c.check("GET", path+"?before=-1", "", "", nil, 400)
}

func (c *consoleTest) checkRulesAndWithdrawal(conversationID, repo string) {
	t := c.t
	t.Helper()
	const target = "fixture-cmd"
	var cfg struct {
		Mode  string
		Rules []permission.Rule
	}
	c.check("POST", "/api/permissions", `{"action":"shell","target":"fixture-cmd","effect":"deny"}`, "", nil, 200)
	// A saved rule cannot loosen a locked one: Task registration and secret files keep asking.
	c.check("POST", "/api/permissions", `{"action":"theora","target":"task_add","effect":"allow"}`, "", nil, 400)
	c.check("POST", "/api/permissions", `{"action":"read","target":"~/.ssh/id*","effect":"allow"}`, "", nil, 400)
	c.getJSON("/api/permissions", &cfg)
	index, locked := -1, -1
	for i, r := range cfg.Rules {
		if r.Target == target {
			index = i
		}
		if r.Locked {
			locked = i
		}
	}
	if cfg.Mode != "edit" || index < 0 || locked < 0 {
		t.Fatal(cfg)
	}
	lockedRule, _ := json.Marshal(cfg.Rules[locked])
	rule, _ := json.Marshal(cfg.Rules[index])
	c.check("DELETE", "/api/permissions/"+strconv.Itoa(locked), string(lockedRule), "", nil, 400)
	c.check("DELETE", "/api/permissions/"+strconv.Itoa(index), string(lockedRule), "", nil, 400)
	c.check("DELETE", "/api/permissions/"+strconv.Itoa(index), string(rule), "", nil, 200)
	id, err := c.db.AddConversationTask(conversationID, repo, "main", map[string]string{"outcome": "확인"}, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	mid, err := c.db.TellFrom(conversationID, id, "전할 말")
	if err != nil {
		t.Fatal(err)
	}
	var detail store.ConsoleDetail
	c.getJSON("/api/tasks/"+id, &detail)
	if detail.Origin == nil || detail.Origin.Conversation != conversationID || len(detail.Origin.Words) != 1 || len(detail.Messages) != 1 {
		t.Fatal(detail)
	}
	if !strings.Contains(string(detail.Messages[0]), `"conversation_id":"`+conversationID+`"`) {
		t.Fatal(string(detail.Messages[0]))
	}
	path := "/api/tasks/" + id + "/messages/" + strconv.FormatInt(mid, 10)
	c.check("DELETE", path, "", "", nil, 200)
	c.getJSON("/api/tasks/"+id, &detail)
	if len(detail.Messages) != 0 {
		t.Fatal(detail.Messages)
	}
}
