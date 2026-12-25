package browser

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/lang"
)

// A stranger is a frame in a page that is of another site. The browser runs it apart from the page as a target of its own, and
// tells this package nothing of what it says. It draws it among the rest all the same, and gives it the keys once it has
// the focus, which it can take by itself. So whatever the page is, for the model it holds nothing but the page's own site: no
// words of a stranger, no picture, and no key. A person sees and uses all of it.

var errStray = lang.Errorf("글쇠가 다른 사이트의 틀로 들어가 누르지 않았다. 그 틀은 모델이 보지도 쓰지도 못한다. 페이지에서 다른 것을 먼저 누르거나, 그 틀이 꼭 필요하면 handover로 사람에게 넘긴다")

// framed notes where a stranger in one of the pages is now.
func (b *Browser) framed(frame, context, address string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, room := range b.rooms {
		for _, s := range room.parts {
			if s.context != context {
				continue
			}
			was, there := s.frames.Swap(frame, address)
			if !there {
				continue
			}
			if _, typed := s.typed.Load(Site(was.(string))); typed { // A login leads on, as it does at a page.
				s.logged(address)
			}
		}
	}
}

// unframed forgets a frame that is gone.
func (b *Browser) unframed(frame string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, room := range b.rooms {
		for _, s := range room.parts {
			s.frames.Delete(frame)
		}
	}
}

// logged notes the site of an address as one where a person may have logged in.
func (s *space) logged(address string) {
	if site := Site(address); site != "" {
		s.typed.Store(site, true)
	}
}

// strangers gives the elements of the page that hold one, by the frame.
func (p *Page) strangers(ctx context.Context) (map[string]string, error) {
	found := map[string]string{}
	for frame := range p.space.frames.Range {
		var owner struct {
			Node int `json:"backendNodeId"`
		}
		var element struct {
			Object remote `json:"object"`
		}
		err := p.call(ctx, "DOM.getFrameOwner", map[string]any{"frameId": frame}, &owner)
		if err == nil {
			err = p.call(ctx, "DOM.resolveNode", map[string]any{"backendNodeId": owner.Node}, &element)
		}
		if _, other := errors.AsType[*failure](err); other { // It is in another page, or in a stranger.
			continue
		}
		if err != nil {
			return nil, err
		}
		found[frame.(string)] = element.Object.ID
	}
	return found, nil
}

// astray tells that the keys go to a stranger now.
func (p *Page) astray(ctx context.Context) error {
	strangers, err := p.strangers(ctx)
	for _, element := range strangers {
		var has bool
		if err := p.do(ctx, "", element, `function() { return this.getRootNode().activeElement === this && this.ownerDocument.hasFocus() }`, &has); err != nil {
			return err
		}
		if has {
			return errStray
		}
	}
	return err
}

// without does something while the page shows no stranger. It fails with ErrMoved when another came meanwhile.
func (p *Page) without(ctx context.Context, do func() error) error {
	hidden, err := p.strangers(ctx)
	if err != nil {
		return err
	}
	for _, element := range hidden {
		var was []string
		if err := p.do(ctx, "", element, hide, &was); err != nil {
			return err
		}
		defer func() { _ = p.do(context.WithoutCancel(ctx), "", element, show, nil, was) }()
	}
	if err := do(); err != nil {
		return err
	}
	now, err := p.strangers(ctx)
	for frame := range now {
		if hidden[frame] == "" {
			return ErrMoved
		}
	}
	return err
}

// The style of the element counts over that of the page but for a transition, which would show it for a while yet.
const (
	hide = `function() {
		const s = this.style, was = ['opacity', 'transition'].flatMap(name => [s.getPropertyValue(name), s.getPropertyPriority(name)])
		for (const [name, value] of [['transition', 'none'], ['opacity', '0']]) s.setProperty(name, value, 'important')
		return was
	}`
	show = `function([opacity, much, transition, very]) {
		const s = this.style
		s.setProperty('opacity', opacity, much)
		getComputedStyle(this).opacity
		s.setProperty('transition', transition, very)
	}`
)
