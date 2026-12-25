package main

import "slices"

// The library shows a window without a frame no smaller than its own size.
var zooms = []float64{1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3}

// zoom shows the console a step larger or smaller, or at its own size again, also the next time it opens.
func (d *desktop) zoom(step string) {
	p, at := d.settings, 0
	now := max(p.Zoom, 1)
	switch step {
	case "in":
		at = slices.IndexFunc(zooms, func(z float64) bool { return z > now })
	case "out":
		at = slices.IndexFunc(zooms, func(z float64) bool { return z >= now }) - 1
	}
	if at < 0 || d.window == nil {
		return
	}
	p.Zoom = zooms[at]
	d.save(p)
	d.window.SetZoom(p.Zoom)
}
