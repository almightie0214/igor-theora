// Package desktop lets the model see and work the windows of other programs of this computer while the person goes on using it.
package desktop

import (
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Reach is how far the model may go in a program.
type Reach int

// The model may do nothing, only read words, see all, press too, or also write.
const (
	None Reach = iota
	Words
	See
	Press
	Write
)

var (
	// ErrMoved is that a window is not what the model saw any more.
	ErrMoved = lang.Errorf("창이 바뀌었다. look으로 다시 본다")
	// ErrPerson is that the person used the window since the model saw it.
	ErrPerson = lang.Errorf("사람이 그 앱을 썼다. look으로 다시 본다")
	// ErrTyping is that the person never let go of the keyboard and the mouse.
	ErrTyping = lang.Errorf("사람이 30초 동안 쉬지 않고 키보드나 마우스를 써서 하지 않았다. 조금 뒤에 다시 한다")
	// ErrHeld is that another conversation is at it.
	ErrHeld = lang.Errorf("다른 대화가 이 PC의 앱을 쓰고 있다. 그 대화의 턴이 끝난 뒤에 한다")
)

// Window is one window of a program that the person has open.
type Window struct {
	ID    int
	Title string
	// App is the file name of its program, which rules and what the person let go by. Name is what the program calls itself.
	App, Name string
	Reach     Reach
	pid       uint32
}

// Thing is something in a window.
type Thing struct {
	Kind, Name, Value string
	Inner             string // the name of what is at the place itself, where a press is meant for what holds it
	X, Y              int    // its middle in the picture
	Text              bool   // it holds words that are written
	Writes            bool   // its words can be put in at once
	Picks             bool   // one of its words is chosen by name
	Secret            bool   // a password
	Off               bool   // it cannot be used now
	On                bool   // it is checked, chosen or open

	id     string
	hidden bool
	how    int  // the pattern that a press goes by, 0 if it has none
	idle   bool // it only shows something, and a press at it is meant for what holds it
	within int  // what holds it, by its number among the things, or -1
}

func (t Thing) takesWords() bool { return t.Text || t.Writes || t.Picks }

// Sight is what the model saw of a window.
type Sight struct {
	Window
	Things []Thing
	JPEG   []byte
	Cut    bool // there was more than is read of one window
	Others []Window

	width, height int
	scale         float64 // pixels of the window for one of the picture
	areas         []area  // where the things are in the picture
	when          uint32  // the last use of the keyboard or the mouse before it
}

type area struct{ left, top, right, bottom int }

// Desk is the desktop of this computer, which one conversation uses at a time.
type Desk struct {
	mu     sync.Mutex
	holder string
	seen   map[int]*Sight
	let    map[string][]string // by conversation the programs that the person let it use until its turn ends
	worker worker
}

// Link is how Theora gets to the windows of a desktop that keeps programs from each other.
type Link struct {
	Desktop string // GNOME or KDE, or nothing where no link is needed
	On      bool   // the person let Theora in
	Why     string // what keeps windows from being worked all the same
}

// Rest tells that the turn of a conversation ended.
func (d *Desk) Rest(conversation string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.let, conversation)
	if d.holder == conversation {
		d.holder, d.seen = "", nil
	}
}

// Let has a conversation use a program until its turn ends.
func (d *Desk) Let(conversation, app string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.let == nil {
		d.let = map[string][]string{}
	}
	d.let[conversation] = append(d.let[conversation], app)
}

// Allowed tells whether the person let a conversation use a program in this turn.
func (d *Desk) Allowed(conversation, app string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Contains(d.let[conversation], app)
}

// Withdraw takes that back.
func (d *Desk) Withdraw(conversation, app string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if left := slices.DeleteFunc(d.let[conversation], func(o string) bool { return o == app }); left != nil {
		d.let[conversation] = left
	}
}

// Seen gives what a conversation saw of a window last in its turn, or nil.
func (d *Desk) Seen(conversation string, window int) *Sight {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.holder != conversation {
		return nil
	}
	return d.seen[window]
}

func (a area) size() int { return (a.right - a.left) * (a.bottom - a.top) }

func (a area) holds(x, y int) bool {
	return x >= a.left && x < a.right && y >= a.top && y < a.bottom
}

// At gives what a press at a place of the picture is meant for, or what words there are.
func (s *Sight) At(x, y int, words bool) (Thing, bool) {
	best := -1
	for i, a := range s.areas {
		if a.holds(x, y) && (best < 0 || a.size() <= s.areas[best].size()) {
			best = i
		}
	}
	if best < 0 {
		return Thing{}, false
	}
	for i := best; i >= 0; i = s.Things[i].within {
		t := s.Things[i]
		if words && t.takesWords() || !words && t.how != 0 {
			t.Inner = s.Things[best].Name
			return t, true
		}
		if !t.idle {
			break
		}
	}
	return s.Things[best], true
}

// Shown gives the things that a person can see and that say something.
func (s *Sight) Shown() (shown []Thing) {
	for i, t := range s.Things {
		if i == 0 || t.hidden || t.Name == "" && t.Value == "" && t.how == 0 && !t.Text { // The first is the window.
			continue
		}
		if t.idle && t.how == 0 && t.within >= 0 && t.Name == s.Things[t.within].Name { // It is what the name of that stands on.
			continue
		}
		shown = append(shown, t)
	}
	return shown
}

// Enter and Delete are the keys by which much is sent and lost.
const Enter, Delete = 0x0d, 0x2e

var keyNames = map[string]uint16{
	"ctrl": 0x11, "shift": 0x10, "alt": 0x12,
	"enter": Enter, "delete": Delete, "tab": 0x09, "escape": 0x1b, "esc": 0x1b, "space": 0x20, "backspace": 0x08, "insert": 0x2d,
	"home": 0x24, "end": 0x23, "pageup": 0x21, "pagedown": 0x22, "left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75, "f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7a, "f12": 0x7b,
}

// Keys reads the name of a key, or of some together, such as Ctrl+Shift+S.
func Keys(name string) (keys []uint16, err error) {
	for part := range strings.SplitSeq(strings.ToLower(name), "+") {
		part = strings.TrimSpace(part)
		if key, ok := keyNames[part]; ok {
			keys = append(keys, key)
		} else if len(part) == 1 && (part[0] >= 'a' && part[0] <= 'z' || part[0] >= '0' && part[0] <= '9') {
			keys = append(keys, uint16(strings.ToUpper(part)[0]))
		} else {
			return nil, lang.Errorf("모르는 키: %s", part)
		}
	}
	has := func(name string) bool { return slices.Contains(keys, keyNames[name]) }
	if has("alt") && has("tab") || has("escape") && (has("alt") || has("ctrl")) {
		return nil, lang.Errorf("다른 앱으로 넘어가는 키는 누르지 않는다")
	}
	return keys, nil
}

func notThere(names []string) error {
	return lang.Errorf("그런 것이 없다. 고를 수 있는 것: %s", strings.Join(names[:min(len(names), 50)], ", "))
}
