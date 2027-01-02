package core

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWebFind(t *testing.T) {
	var ref Ref
	var shown *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		shown = NewSignal(cx, true)
		return Show{When: shown.Get, Then: func(*Scope) Node {
			return WebView{Ref: &ref, Source: WebHTML("<p>hi</p>", ""), Style: Style{Width: Pt(100), Height: Pt(100)}}
		}}
	})
	h.commit()
	type answer struct {
		found WebFindResult
		err   error
	}
	var answers []answer
	find := func(f WebFind) *driver.MountItem {
		t.Helper()
		ref.Find(f, func(found WebFindResult, err error) { answers = append(answers, answer{found, err}) })
		item := command(h.commit(), driver.ItemWebCommand)
		if item == nil || item.WebCommand != driver.WebFindText || item.ID != ref.n.id {
			t.Fatalf("Find sent %+v", item)
		}
		if got, _ := item.Data().(*driver.WebFind); got == nil || *got != f {
			t.Fatalf("Find sent %+v, want %+v", item.Data(), f)
		}
		return item
	}
	take := func() []answer {
		got := answers
		answers = nil
		return got
	}

	item := find(WebFind{Text: "hi", Backward: true, MatchCase: true})
	want := WebFindResult{Found: true, Matches: 3}
	ev := driver.WebFindAnswer(item.Count, want, nil)
	h.tree.Dispatch(ev)
	h.tree.Dispatch(ev)
	if got := take(); len(got) != 1 || got[0] != (answer{want, nil}) {
		t.Errorf("answered %+v, want %+v once", got, want)
	}

	item = find(WebFind{Text: "hi"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventFiles, Count: item.Count, Text: driver.NoWebFind})
	if got := take(); len(got) != 1 || ErrorCode(got[0].err) != CodeUnavailable {
		t.Errorf("a platform that cannot find answered %+v, want CodeUnavailable", got)
	}

	// What the web view still owes ends with its process, and with the view.
	item = find(WebFind{Text: "a"})
	find(WebFind{Text: "b"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventError, ID: ref.n.id, Data: &driver.WebFailure{Err: driver.ErrWebProcessGone}})
	h.tree.Dispatch(driver.WebFindAnswer(item.Count, want, nil))
	if got := take(); len(got) != 2 || !errors.Is(got[0].err, ErrWebProcessGone) || !errors.Is(got[1].err, ErrWebProcessGone) {
		t.Errorf("after the process ended: %+v, want ErrWebProcessGone twice", got)
	}
	find(WebFind{Text: "c"})
	shown.Set(false)
	h.commit()
	h.drain()
	if got := take(); len(got) != 1 || !errors.Is(got[0].err, ErrWebViewClosed) {
		t.Errorf("after the view closed: %+v, want ErrWebViewClosed", got)
	}
	ref.Find(WebFind{Text: "d"}, func(found WebFindResult, err error) { answers = append(answers, answer{found, err}) })
	if got := take(); len(got) != 1 || !errors.Is(got[0].err, ErrWebViewClosed) {
		t.Errorf("without a view: %+v, want ErrWebViewClosed", got)
	}
	ref.Find(WebFind{}, nil)
}
