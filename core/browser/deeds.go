package browser

import (
	"context"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Keys are those that the model can press.
var Keys = map[string]int{"Enter": 13, "Tab": 9, "Escape": 27, "ArrowUp": 38, "ArrowDown": 40, "ArrowLeft": 37, "ArrowRight": 39}

// reach is where a thing shows, or why it cannot be pressed.
type reach struct {
	X, Y       float64
	Gone, List bool
	Over       *string // what covers it
}

// point shows on all screens where the model does something.
func (p *Page) point(at reach) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, v := range p.views {
		v.say(Said{Pressed: &Spot{at.X * p.shrunk(), at.Y * p.shrunk()}})
	}
}

// Press has the model press a thing that it saw.
func (p *Page) Press(ctx context.Context, t Thing) (Done, error) {
	return p.act(ctx, func() error {
		var at reach
		if err := p.at(ctx, t, spot, &at); err != nil {
			return err
		}
		switch {
		case at.Gone:
			return ErrMoved
		case at.Over != nil && *at.Over == "":
			return lang.Errorf("보이지 않아 누를 수 없다")
		case at.Over != nil:
			return lang.Errorf("다른 것이 덮고 있어 누를 수 없다: %q", *at.Over)
		case at.List:
			return lang.Errorf("고르는 목록이다. type으로 고를 것의 이름을 준다")
		}
		if err := p.aside(ctx, at.X, at.Y); err != nil {
			return err
		}
		p.point(at)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ctx = context.WithoutCancel(ctx) // What is pressed is let go of too.
		for _, kind := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
			mouse := map[string]any{"type": kind, "x": at.X, "y": at.Y}
			if kind != "mouseMoved" {
				mouse["button"], mouse["clickCount"] = "left", 1
			}
			if err := p.call(ctx, "Input.dispatchMouseEvent", mouse, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// Write has the model write in a thing that it saw, in place of what is there.
func (p *Page) Write(ctx context.Context, t Thing, text string, enter bool) (Done, error) {
	return p.act(ctx, func() error {
		var at reach
		if err := p.at(ctx, t, spot, &at); err != nil {
			return err
		}
		if at.Over == nil && !at.Gone {
			p.point(at)
		}
		var is string
		if err := p.at(ctx, t, ready, &is, text); err != nil {
			return err
		}
		var err error
		switch is {
		case "gone":
			return ErrMoved
		case "off":
			return lang.Errorf("지금은 쓸 수 없는 칸이다")
		case "none":
			return lang.Errorf("목록에 그런 이름이 없다")
		case "not":
			return lang.Errorf("글을 넣는 칸이 아니다")
		case "form":
			return lang.Errorf("칸이 받는 모양이 아니다. 날짜는 2026-01-31, 시각은 09:30처럼 쓴다")
		case "write":
			if text == "" {
				err = p.key(ctx, "Delete", 46)
			} else {
				err = p.give(ctx, "Input.insertText", map[string]any{"text": text})
			}
		}
		if err == nil && enter {
			err = p.key(ctx, "Enter", Keys["Enter"])
		}
		return err
	})
}

// Key has the model press one of the Keys.
func (p *Page) Key(ctx context.Context, name string) (Done, error) {
	return p.act(ctx, func() error { return p.key(ctx, name, Keys[name]) })
}

// give sends what goes to whatever has the focus.
func (p *Page) give(ctx context.Context, method string, what any) error {
	if err := p.astray(ctx); err != nil {
		return err
	}
	return p.call(ctx, method, what, nil)
}

func (p *Page) key(ctx context.Context, name string, number int) error {
	in := Input{Do: "key", Key: name, Code: name, Number: number}
	if name == "Enter" {
		in.Text = "\r"
	}
	err := p.give(ctx, "Input.dispatchKeyEvent", in.press())
	if err == nil {
		in.Do = "keyup"
		err = p.call(ctx, "Input.dispatchKeyEvent", in.press(), nil)
	}
	return err
}

// Scroll has the model turn the page by most of what shows of it.
func (p *Page) Scroll(ctx context.Context, up bool) (Done, error) {
	return p.act(ctx, func() error {
		var at struct{ Width, Height float64 }
		if err := p.do(ctx, p.target, "", shown, &at); err != nil {
			return err
		}
		by := at.Height * 0.8
		if up {
			by = -by
		}
		var err error
		for _, spot := range [][2]float64{{0.5, 0.5}, {0.5, 0.1}, {0.5, 0.9}, {0.05, 0.5}, {0.95, 0.5}} { // A stranger often sits in the middle.
			x, y := at.Width*spot[0], at.Height*spot[1]
			if err = p.aside(ctx, x, y); err == nil {
				return p.call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": x, "y": y, "deltaX": 0, "deltaY": by}, nil)
			}
		}
		return err
	})
}

// Size has the model give the page one of the Widths.
func (p *Page) Size(ctx context.Context, width int) (Done, error) {
	return p.act(ctx, func() error { p.Resize(width); return nil })
}
