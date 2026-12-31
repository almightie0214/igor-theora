package desktop

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"runtime"
	"slices"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"github.com/almightie0214/igor-theora/core/lang"
)

type (
	rect  struct{ left, top, right, bottom int32 }
	point struct{ x, y int32 }
)

// quiet is for how long the person has to leave the keyboard and the mouse before anything is done. A program may come to the front by
// what is done, and would get what they type until they have theirs back.
const quiet, patience = 700 * time.Millisecond, 30 * time.Second

// widest side of the picture that the model gets.
const widest = 1600

// most elements that are read of one window.
const mostElements = 5000

// worker has a thread that works other programs.
type worker struct {
	once sync.Once
	jobs chan func(*automation)
	err  error
}

// do has the thread do something. A program that holds it up does not hold up the caller once that gives up.
func (d *Desk) do(ctx context.Context, job func(*automation) error) error {
	w := &d.worker
	w.once.Do(func() {
		w.jobs = make(chan func(*automation))
		ready := make(chan error)
		go func() {
			runtime.LockOSThread() // for good
			a, err := newAutomation()
			if ready <- err; err != nil {
				return
			}
			for job := range w.jobs {
				job(a)
			}
		}()
		w.err = <-ready
	})
	if w.err != nil {
		return lang.Errorf("앱 조작 기능을 켜지 못함: %w", w.err)
	}
	done := make(chan error, 1)
	select {
	case w.jobs <- func(a *automation) {
		if ctx.Err() == nil {
			done <- job(a)
		}
	}:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// Windows lists what the person has open, from the window in front.
func (d *Desk) Windows(ctx context.Context) (list []Window, err error) {
	err = d.do(ctx, func(a *automation) error {
		all, err := a.windows()
		list = slices.DeleteFunc(all, func(w Window) bool { return w.Title == "" })
		return err
	})
	return list, err
}

// Window tells of one window.
func (d *Desk) Window(ctx context.Context, id int) (w Window, err error) {
	err = d.do(ctx, func(a *automation) (err error) {
		w, err = a.find(id)
		return err
	})
	return w, err
}

// hold gives the desktop to a conversation until its turn ends.
func (d *Desk) hold(conversation string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.holder != "" && d.holder != conversation {
		return ErrHeld
	}
	d.holder = conversation
	return nil
}

// Look sees a window without bringing it to the front.
func (d *Desk) Look(ctx context.Context, conversation string, id int) (s *Sight, err error) {
	if err := d.hold(conversation); err != nil {
		return nil, err
	}
	err = d.do(ctx, func(a *automation) error {
		w, err := a.find(id)
		if err != nil {
			return err
		}
		if w.Reach == None {
			return lang.Errorf("%s: 조작할 수 없는 앱이다", w.Name)
		}
		if err := a.unhide(w); err != nil {
			return err
		}
		all, err := a.readAwake(ctx, w)
		if err != nil {
			return err
		}
		defer letGo(all)
		if slices.ContainsFunc(all, func(e *element) bool { return e.terminal }) { // under a name that nobody knows
			return lang.Errorf("%s: 터미널이라 조작할 수 없다", w.Name)
		}
		if s, err = a.sight(w, all); err != nil {
			return err
		}
		open, err := a.windows()
		for _, o := range open { // A menu or a list that opened is a window of its own.
			if o.pid == w.pid && o.ID != w.ID && o.Reach == w.Reach {
				s.Others = append(s.Others, o)
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil {
		d.seen = map[int]*Sight{}
	}
	d.seen[id] = s
	return s, nil
}

func (a *automation) sight(w Window, all []*element) (*Sight, error) {
	at := a.boundsOf(w.ID)
	s := &Sight{Window: w, width: int(at.right - at.left), height: int(at.bottom - at.top), when: a.lastInput(), Cut: len(all) >= mostElements}
	s.scale = max(1, float64(max(s.width, s.height))/widest)
	numbers := map[*element]int{}
	for i, e := range all {
		numbers[e] = i
		in := func(v, from int32) int { return int(float64(v-from) / s.scale) }
		r := rect{max(e.area.left, at.left), max(e.area.top, at.top), min(e.area.right, at.right), min(e.area.bottom, at.bottom)}
		if r.left >= r.right || r.top >= r.bottom {
			r = rect{at.left, at.top, at.left, at.top}
			e.hidden = true
		}
		place := area{in(r.left, at.left), in(r.top, at.top), in(r.right, at.left), in(r.bottom, at.top)}
		e.X, e.Y, e.within = (place.left+place.right)/2, (place.top+place.bottom)/2, -1
		if e.parent != nil {
			e.within = numbers[e.parent]
		}
		if e.hidden {
			place = area{}
		}
		s.Things, s.areas = append(s.Things, e.Thing), append(s.areas, place)
	}
	if w.Reach == Words {
		return s, nil
	}
	picture, err := a.capture(w.ID, at)
	if err != nil {
		return nil, lang.Errorf("%s의 화면을 찍지 못함: %w", w.Name, err)
	}
	if s.scale > 1 {
		small := image.NewRGBA(image.Rect(0, 0, int(float64(s.width)/s.scale), int(float64(s.height)/s.scale)))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), picture, picture.Bounds(), draw.Src, nil)
		picture = small
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	s.JPEG = out.Bytes()
	return s, nil
}

// on gives where a place of the picture is on the screen.
func (a *automation) on(s *Sight, x, y int) point {
	at := a.boundsOf(s.ID)
	return point{at.left + int32(float64(x)*s.scale), at.top + int32(float64(y)*s.scale)}
}

// untilQuiet waits until the person does nothing.
func (a *automation) untilQuiet(ctx context.Context) error {
	for began := time.Now(); time.Since(began) < patience; {
		if a.rests() {
			return nil
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return ErrTyping
}

// act does something at a place of what a conversation saw, if that is still so. at is nil for what has no place, and do gets the
// window then.
func (d *Desk) act(ctx context.Context, conversation string, s *Sight, at *Thing, do func(*automation, *element) error) error {
	if err := d.hold(conversation); err != nil {
		return err
	}
	return d.do(ctx, func(a *automation) error {
		if err := a.untilQuiet(ctx); err != nil {
			return err
		}
		w, err := a.find(s.ID)
		if err != nil {
			return err
		}
		if w.pid != s.pid || w.App != s.App || w.Reach != s.Reach {
			return ErrMoved
		}
		if a.front() == s.ID && a.usedSince(s.when) {
			return ErrPerson
		}
		all, err := a.read(w)
		if err != nil {
			return err
		}
		defer letGo(all)
		on := all[0]
		if at != nil {
			i := slices.IndexFunc(all, func(e *element) bool { // The title of a window may tell the time.
				return e.id == at.id && e.Kind == at.Kind && (e.Name == at.Name || e.parent == nil)
			})
			if now := a.boundsOf(s.ID); i < 0 || int(now.right-now.left) != s.width || int(now.bottom-now.top) != s.height {
				return ErrMoved
			}
			on = all[i]
		}
		there := a.front()
		err = do(a, on)
		if kept := a.giveBack(w, there); err == nil {
			err = kept
		}
		return err
	})
}
