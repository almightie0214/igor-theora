package browser

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Area is where something shows in the picture of a page.
type Area struct {
	Spot
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Picked is something of a page that a person picked for the message box.
type Picked struct {
	Text string `json:"text"`
	// HTML is what it is made of, and Local that the page is of this computer. Of others only what they show is taken.
	HTML  string `json:"html,omitempty"`
	Local bool   `json:"local,omitempty"`
}

var errNoWords = lang.Errorf("바깥 페이지에서는 보이는 글만 넣습니다. 글이 있는 곳을 고르세요")

// point tells a screen where the thing under its pointer is, and what it is if the person picks it. Nothing of it gets to the page.
func (v *View) point(in Input) {
	var found *struct {
		Area
		At, Name, Text, HTML string
	}
	if err := v.page.ask(pointed, &found, in.X, in.Y, in.Do == "pick"); err != nil {
		if in.Do == "pick" {
			v.say(Said{Wrong: err})
		}
		return
	}
	if found == nil {
		return
	}
	if in.Do == "point" {
		v.say(Said{Under: &found.Area})
		return
	}
	is := Picked{Text: cut(strings.TrimSpace(found.Text), 2000)}
	if is.Local = Site(found.At) == ""; is.Local {
		if is.HTML = cut(found.HTML, 4000); is.Text == "" {
			is.Text = cut(found.Name, 200)
		}
	} else if is.Text == "" {
		v.say(Said{Wrong: errNoWords})
		return
	}
	v.say(Said{Picked: &is})
}

const pointed = `(x, y, all) => {` + inner + `
	const {e: hit, dx, dy} = inner(document, x / view.scale + view.offsetLeft, y / view.scale + view.offsetTop)
	if (!hit || /^(HTML|BODY)$/.test(hit.tagName)) return null
	const e = hit.closest('a[href], button, select, textarea, input, summary, [role=button], [role=link], [role=tab], [role=menuitem], [role=checkbox], [role=switch], [role=option]') ?? hit.closest('svg') ?? hit
	const r = e.getBoundingClientRect(), at = {...seen(r.left + dx, r.top + dy), width: r.width * view.scale, height: r.height * view.scale}
	return all ? {...at, At: location.href, Text: e.innerText ?? '', Name: e.ariaLabel || e.labels?.[0]?.innerText || e.placeholder || e.alt || e.title || '', HTML: e.outerHTML} : at
}`
