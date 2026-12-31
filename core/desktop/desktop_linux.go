package desktop

import (
	"context"
	"errors"
)

type worker struct{}

// Works tells whether windows can be worked on this computer. Without it the model has no tool for the rest.
func (d *Desk) Works() bool { return false }

// Windows lists what the person has open.
func (d *Desk) Windows(context.Context) ([]Window, error) { return nil, errors.ErrUnsupported }

// Window tells of one window.
func (d *Desk) Window(context.Context, int) (Window, error) { return Window{}, errors.ErrUnsupported }

// Look sees a window without bringing it to the front.
func (d *Desk) Look(context.Context, string, int) (*Sight, error) { return nil, errors.ErrUnsupported }

// Press presses a place.
func (d *Desk) Press(context.Context, string, *Sight, Thing, int, int, bool, bool) error {
	return errors.ErrUnsupported
}

// Write puts words into a field.
func (d *Desk) Write(context.Context, string, *Sight, Thing, int, int, bool, string) error {
	return errors.ErrUnsupported
}

// Key presses keys.
func (d *Desk) Key(context.Context, string, *Sight, *Thing, bool, []uint16) error {
	return errors.ErrUnsupported
}

// Scroll turns what is at a place by a page.
func (d *Desk) Scroll(context.Context, string, *Sight, Thing, bool) error {
	return errors.ErrUnsupported
}
