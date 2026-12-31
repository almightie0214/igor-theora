package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// gnome is a desktop that keeps programs from each other's windows. An extension in it connects to here and does what it is told.
type gnome struct {
	conn    *net.UnixConn
	answers *json.Decoder
	ended   atomic.Bool
}

// door is where the extension connects. It stays open until Theora ends, so that the extension comes back after the screen was locked.
var door struct {
	*net.UnixListener
	knocks chan *net.UnixConn
}

func openDoor() error {
	if door.UnixListener != nil {
		return nil
	}
	session := os.Getenv("XDG_RUNTIME_DIR")
	if session == "" {
		return lang.Errorf("로그인한 데스크톱의 임시 폴더를 알 수 없다(XDG_RUNTIME_DIR)")
	}
	folder := filepath.Join(session, "theora")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	old, err := filepath.Glob(filepath.Join(folder, "desktop-*.sock"))
	if err != nil {
		return err
	}
	for _, path := range old { // of a Theora that was killed
		pid := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "desktop-"), ".sock")
		if _, err := os.Stat("/proc/" + pid); !errors.Is(err, os.ErrNotExist) && pid != strconv.Itoa(os.Getpid()) {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Net: "unix", Name: filepath.Join(folder, "desktop-"+itoa(os.Getpid())+".sock")})
	if err != nil {
		return err
	}
	knocks := make(chan *net.UnixConn, 1)
	door.UnixListener, door.knocks = listener, knocks
	go func() {
		for {
			conn, err := listener.AcceptUnix()
			if err != nil {
				return
			}
			select { // The last one counts.
			case old := <-knocks:
				old.Close()
			default:
			}
			knocks <- conn
		}
	}()
	return nil
}

// Close takes away what the extension connects to.
func (d *Desk) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), answerWithin)
	defer cancel()
	return d.do(ctx, func(*automation) error {
		if door.UnixListener == nil {
			return nil
		}
		err := door.UnixListener.Close()
		door.UnixListener = nil
		return err
	})
}

func openGNOME() (screen, error) {
	if on, err := linked(); err != nil {
		return nil, err
	} else if !on {
		return nil, lang.Errorf("GNOME에서는 설정 → 권한의 GNOME 연결을 켜야 앱을 조작할 수 있다")
	}
	fresh := door.UnixListener == nil
	if err := openDoor(); err != nil {
		return nil, err
	}
	wait := 50 * time.Millisecond
	if fresh {
		wait = 1500 * time.Millisecond
	}
	select {
	case conn := <-door.knocks:
		return &gnome{conn: conn, answers: json.NewDecoder(conn)}, nil
	case <-time.After(wait):
		return nil, lang.Errorf("GNOME 연결을 켰지만 GNOME이 답하지 않는다. 처음 켰으면 로그아웃했다가 다시 로그인하고, 화면이 잠겨 있으면 푼다")
	}
}

// gone tells also of an extension that came back, as it does after the screen was locked.
func (g *gnome) gone() bool { return g.ended.Load() || len(door.knocks) > 0 }

// tell has the extension do something and takes what it gives.
func (g *gnome) tell(into any, what string, args ...any) (err error) {
	if args == nil {
		args = []any{}
	}
	line, err := json.Marshal(map[string]any{"do": what, "with": args})
	if err != nil {
		return err
	}
	var answer struct {
		Gives json.RawMessage `json:"gives"`
		Error string          `json:"error"`
	}
	if err = g.conn.SetDeadline(time.Now().Add(answerWithin)); err == nil {
		if _, err = g.conn.Write(append(line, '\n')); err == nil {
			err = g.answers.Decode(&answer)
		}
	}
	if err != nil {
		g.ended.Store(true)
		return errors.Join(lang.Errorf("GNOME 연결이 끊겼다: %w", err), g.conn.Close())
	}
	if answer.Error != "" {
		return errors.New(answer.Error)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer.Gives, into)
}

func (g *gnome) panes() (all []pane, err error) {
	var windows []struct {
		ID                 int
		Title, Class, Name string
		PID                uint32
		At, Full           [4]int32
		Hidden, Popup      bool
	}
	if err := g.tell(&windows, "windows"); err != nil {
		return nil, err
	}
	for _, w := range windows {
		p := pane{Window: Window{ID: w.ID, Title: w.Title, Name: w.Name, pid: w.PID}, full: w.Full[2], hidden: w.Hidden, popup: w.Popup}
		p.at = rect{w.At[0], w.At[1], w.At[0] + w.At[2], w.At[1] + w.At[3]}
		p.inset = point{w.At[0] - w.Full[0], w.At[1] - w.Full[1]}
		p.named(w.Class)
		all = append(all, p)
	}
	return all, nil
}

type gnomeState struct{ Front, X, Y, Keys, Idle int }

func (g *gnome) state() (s gnomeState, err error) { return s, g.tell(&s, "state") }

func (g *gnome) front() int {
	s, _ := g.state() // Without an answer nothing is in front.
	return s.Front
}

func (g *gnome) cursor() (point, error) {
	s, err := g.state()
	return point{int32(s.X), int32(s.Y)}, err
}

func (g *gnome) idle() (time.Duration, error) {
	s, err := g.state()
	return time.Duration(s.Idle) * time.Millisecond, err
}

func (g *gnome) held() bool {
	s, err := g.state()
	const shift, control, alt, super, buttons = 1, 4, 8, 64, 7 << 8
	return err != nil || s.Keys&(shift|control|alt|super|buttons) != 0
}

func (g *gnome) under(p point) (id int) {
	if g.tell(&id, "under", p.x, p.y) != nil {
		return 0
	}
	return id
}

func (g *gnome) capture(p pane) (*image.RGBA, error) {
	var picture string
	if err := g.tell(&picture, "picture", p.ID); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(picture)
	if err != nil {
		return nil, err
	}
	drawn, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, drawn.Bounds().Dx(), drawn.Bounds().Dy()))
	draw.Draw(out, out.Rect, image.White, image.Point{}, draw.Src) // for what shows through
	draw.Draw(out, out.Rect, drawn, drawn.Bounds().Min, draw.Over)
	return out, nil
}

func (g *gnome) raise(id int) error { return g.tell(nil, "raise", id) }
func (g *gnome) show(id int) error  { return g.tell(nil, "show", id) }
func (g *gnome) back(_ int, above []int, focus int) error {
	return g.tell(nil, "back", append([]int{}, above...), focus)
}
func (g *gnome) move(p point) error        { return g.tell(nil, "move", p.x, p.y) }
func (g *gnome) click(times int) error     { return g.tell(nil, "click", times) }
func (g *gnome) wheel(up bool) error       { return g.tell(nil, "wheel", up) }
func (g *gnome) chord(keys []uint32) error { return g.tell(nil, "chord", keys) }
func (g *gnome) words(text string) error   { return g.tell(nil, "words", text) }
