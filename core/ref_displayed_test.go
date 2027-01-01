package core

import "testing"

func TestRefDisplayed(t *testing.T) {
	var hidden *Signal[bool]
	var invisible *Signal[bool]
	var mounted *Signal[bool]
	var outer, inner, shown Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		hidden = NewSignal(cx, false)
		invisible = NewSignal(cx, false)
		mounted = NewSignal(cx, true)
		return View{
			Ref: &outer,
			StyleFunc: func() Style {
				if hidden.Get() {
					return Style{Display: DisplayNone}
				}
				return Style{}
			},
			Children: []Node{
				View{Ref: &inner, StyleFunc: func() Style {
					if invisible.Get() {
						return Style{Visibility: VisibilityHidden}
					}
					return Style{}
				}},
				Show{When: mounted.Get, Then: func(*Scope) Node { return View{Ref: &shown} }},
			},
		}
	})
	h.commit()
	if !outer.Displayed() || !inner.Displayed() || !shown.Displayed() {
		t.Fatalf("initial Displayed = outer %v, inner %v, shown %v; want all true", outer.Displayed(), inner.Displayed(), shown.Displayed())
	}

	hidden.Set(true)
	h.commit()
	if outer.Displayed() || inner.Displayed() || shown.Displayed() {
		t.Fatalf("under DisplayNone Displayed = outer %v, inner %v, shown %v; want all false", outer.Displayed(), inner.Displayed(), shown.Displayed())
	}

	hidden.Set(false)
	invisible.Set(true)
	h.commit()
	if !outer.Displayed() || inner.Displayed() || !shown.Displayed() {
		t.Fatalf("around VisibilityHidden Displayed = outer %v, inner %v, shown %v; want true, false, true", outer.Displayed(), inner.Displayed(), shown.Displayed())
	}

	invisible.Set(false)
	mounted.Set(false)
	h.commit()
	if !outer.Displayed() || !inner.Displayed() || shown.Displayed() {
		t.Fatalf("after unmount Displayed = outer %v, inner %v, shown %v; want true, true, false", outer.Displayed(), inner.Displayed(), shown.Displayed())
	}

	var zero Ref
	if zero.Displayed() {
		t.Fatal("zero Ref.Displayed() = true, want false")
	}
}

func TestRefDisplayedOnCoveredStackPage(t *testing.T) {
	var routes *Signal[[]string]
	var home, detail Ref
	h := newPhone(t, phone, func(cx *Scope) Node {
		routes = NewSignalFunc(cx, []string{"Home"}, nil)
		return Stack{Style: Style{FlexGrow: 1}, Children: []Node{
			Each(routes.Get, func(r string) string { return r }, func(cx *Scope, r func() string, _ func() int) Node {
				name := r()
				ref := &home
				if name == "Detail" {
					ref = &detail
				}
				return Screen{Title: name, TestID: "screen-" + name, HeaderHidden: true, Children: []Node{
					View{Ref: ref, TestID: "page-" + name, Style: Style{FlexGrow: 1}},
				}}
			}),
		}}
	})
	h.commit()
	if !home.Displayed() || detail.Displayed() {
		t.Fatalf("top page Displayed = home %v, detail %v; want true, false", home.Displayed(), detail.Displayed())
	}

	routes.Set([]string{"Home", "Detail"})
	h.commit()
	if home.Displayed() || !detail.Displayed() {
		t.Fatalf("covered page Displayed = home %v, detail %v; want false, true", home.Displayed(), detail.Displayed())
	}

	routes.Set([]string{"Home"})
	h.commit()
	if !home.Displayed() || detail.Displayed() {
		t.Fatalf("after pop Displayed = home %v, detail %v; want true, false", home.Displayed(), detail.Displayed())
	}
}
