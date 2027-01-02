package main_test

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// testDesk is a desktop with windows of programs that the test opened.
type testDesk struct {
	env     []string
	suffix  string                       // what the name of a program ends in there
	orange  bool                         // its windows are of that color where nothing is
	front   bool                         // a program may take the focus there, for nobody types
	begin   func(*sandboxChat)           // has the console work it
	end     func(*sandboxChat)           // takes that back
	show    func(*testing.T, string) int // starts a program with a window, and gives its number if that is known
	inFront func(window int) bool        // whether the program got the focus from the person
}

// deskTurn is one turn in which the model uses programs, for what it saw holds until the turn ends.
type deskTurn struct {
	*sandboxChat
	desk   testDesk
	window int
	req    chatRequest
	out    string
}

func (d *deskTurn) call(fields ...any) codex.Response {
	return testdir.CallReply("computer", append(fields, "window", d.window)...)
}

// did waits for what came of a call, after the person answered the card that it needs.
func (d *deskTurn) did(what, decision string) string {
	d.t.Helper()
	if decision != "" {
		p := d.sandboxPending()
		if again := p.Reason != ""; p.Action != "computer" || p.Target != "fixture-desk"+d.desk.suffix || again != (p.Keep == "") || again != (what != "look") {
			d.t.Fatalf("%s: card: %+v", what, p)
		}
		d.answerFor(p, decision, "", 200)
	}
	d.req = receive(d.t, d.provider, d.eventsCh, what)
	d.out = testdir.ToolOutput(d.req.input, "")
	return d.out
}

func (d *deskTurn) act(want, decision string, fields ...any) {
	d.t.Helper()
	d.req.reply <- d.call(fields...)
	if out := d.did(fmt.Sprint(fields...), decision); !strings.Contains(out, want) {
		d.t.Fatalf("%v: no %q in %s", fields, want, out)
	}
	if d.desk.inFront(d.window) {
		d.t.Fatalf("%v: the program kept the focus", fields)
	}
}

// at finds where a thing is in the picture.
func (d *deskTurn) at(kind string) (x, y int) {
	d.t.Helper()
	m := regexp.MustCompile(kind + ` \((\d+),(\d+)\)`).FindStringSubmatch(d.out)
	if m == nil {
		d.t.Fatalf("no %s in %s", kind, d.out)
	}
	x, _ = strconv.Atoi(m[1])
	y, _ = strconv.Atoi(m[2])
	return x, y
}

// pictured checks the picture of the window that the model got.
func (d *deskTurn) pictured() {
	d.t.Helper()
	i := slices.IndexFunc(d.req.input.Items, func(item codex.Item) bool { return len(item.Images) > 0 })
	if i < 0 {
		d.t.Fatal("no picture of the window")
	}
	picture, err := jpeg.Decode(bytes.NewReader(d.req.input.Items[i].Images[0].Data))
	if err != nil {
		d.t.Fatal(err)
	}
	if d.desk.orange {
		size := picture.Bounds().Size()
		r, g, b, _ := picture.At(size.X-40, size.Y-40).RGBA()
		if near := func(got uint32, want int) bool { return max(int(got>>8)-want, want-int(got>>8)) < 12 }; !near(r, 230) || !near(g, 120) || !near(b, 20) {
			d.t.Fatalf("the picture shows %d,%d,%d where the window is orange", r>>8, g>>8, b>>8)
		}
	}
}

// The model uses a program behind the person's windows once they let it, and is asked again of what cannot be undone, in every mode. It
// hears no title before that, and reaches no terminal and nothing that a rule keeps it from.
func TestConsoleComputer(t *testing.T) {
	t.Parallel()
	if ranApart(t) {
		return
	}
	for name, start := range testDesks() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			desk := start(t)
			c := actionConsole(t, nil, desk.env...)
			desk.begin(c)
			useDesk(c, desk)
			desk.end(c)
		})
	}
}

func useDesk(c *sandboxChat, desk testDesk) {
	t := c.t
	c.mode = "full"
	c.sandboxOpen()
	d := &deskTurn{sandboxChat: c, desk: desk, window: desk.show(t, "fixture-desk")}
	terminal := desk.show(t, "putty")

	c.sandboxSend("List", testdir.CallReply("computer", "action", "apps"))
	out := c.sandboxResult("List")
	listed := regexp.MustCompile(`(\d+): fixture-desk`).FindStringSubmatch(out)
	if listed == nil || strings.Contains(out, "counted=") || strings.Contains(out, "putty") {
		t.Fatal(out)
	}
	if number, _ := strconv.Atoi(listed[1]); d.window == 0 {
		d.window = number
	} else if d.window != number {
		t.Fatal(out)
	}
	c.sandboxSend("Refused", d.call("action", "look"))
	c.sandboxAnswer(c.sandboxPending(), "deny")
	if out := c.sandboxResult("Refused"); strings.Contains(out, "counted=") {
		t.Fatal(out)
	}

	c.sandboxSend("Use it", d.call("action", "look"))
	if out := d.did("look", "conversation"); !strings.Contains(out, "counted=0") {
		t.Fatal(out)
	}
	d.pictured()
	inFront := func(want string, fields ...any) {
		if desk.front {
			d.act(want, "", append(fields, "front", true)...)
		}
	}
	x, y := d.at(`"Count"`)
	d.act("counted=1", "", "action", "click", "x", x, "y", y)
	inFront("counted=2", "action", "click", "x", x, "y", y)
	d.act("touched=1", "", "action", "click", "x", x, "y", y+200) // Nothing tells of that place.
	d.act("touched=12", "", "action", "click", "x", x, "y", y+200, "double", true)
	inFront("touched=13", "action", "click", "x", x, "y", y+200)
	x, y = d.at(`"Delete"`)
	d.act("사람이 거부함", "deny", "action", "click", "x", x, "y", y)
	d.act("사람이 거부함", "", "action", "click", "x", x, "y", y)
	d.req.reply <- testdir.Text("Not deleted.")
	c.waitReply(c.eventsCh, c.path, "Not deleted.")
	c.sandboxSend("Delete it now", d.call("action", "look"))
	d.did("look", "")
	x, y = d.at(`"Delete"`)
	d.act("deleted=1", "allow_once", "action", "click", "x", x, "y", y)
	x, y = d.at(`""`)
	d.act("text=한글 12", "", "action", "type", "x", x, "y", y, "text", "한글 12")
	d.act("text=한글 12", "", "action", "key", "x", x, "y", y, "key", "End")
	d.act("text=한글 123", "", "action", "key", "x", x, "y", y, "key", "3")
	inFront("text=한글 1234", "action", "key", "x", x, "y", y, "key", "4")
	d.act("사람이 거부함", "deny", "action", "key", "x", x, "y", y, "key", "Enter")
	d.act("고를 수 있는 것: Red, Green", "", "action", "type", "x", x-100, "y", y+50, "text", "Blue")
	d.act("chosen=Green", "", "action", "type", "x", x-100, "y", y+50, "text", "Green")

	own := d.window
	other := *c // Another conversation waits until this one's turn is over.
	other.sandboxOpen()
	other.sandboxSend("Also use it", d.call("action", "look"))
	other.sandboxAnswer(other.sandboxPending(), "allow_once")
	if out := other.sandboxResult("Also use it"); !strings.Contains(out, "다른 대화가") {
		t.Fatal(out)
	}
	if terminal != 0 {
		d.window = terminal
		d.act("조작할 수 없는 앱이다", "", "action", "look")
		d.window = own
	}
	rule := map[string]string{"action": "computer", "target": "Fixture-Desk", "effect": "allow"}
	c.call("POST", "/api/permissions", rule, 400)
	rule["effect"] = "deny"
	c.call("POST", "/api/permissions", rule, 200)
	d.act("거부 규칙", "", "action", "look")
	d.req.reply <- testdir.Text("Done.")
	c.sandboxWait("the end of the turn", func(v conversation.View) bool { return v.Status == "idle" })
}
