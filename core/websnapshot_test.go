package core

import (
	"bytes"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWebSnapshotRequest(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return WebView{Ref: &ref, Source: WebHTML("<p>hi</p>", ""), Style: Style{Width: Pt(100), Height: Pt(100)}}
	})
	h.commit()
	var got []byte
	var gotErr error
	calls := 0
	ref.Snapshot(WebSnapshot{FullPage: true, PDF: true}, func(data []byte, err error) { got, gotErr, calls = data, err, calls+1 })
	item := command(h.commit(), driver.ItemWebCommand)
	if item == nil || item.WebCommand != driver.WebSnapshotPage || item.ID != ref.n.id || calls != 0 {
		t.Fatalf("snapshot request = %+v after %d callbacks", item, calls)
	}
	if opts, _ := item.Data().(*driver.WebSnapshot); opts == nil || !opts.FullPage || !opts.PDF {
		t.Fatalf("snapshot options = %+v, want the whole page as a PDF", item.Data())
	}
	answer := driver.CaptureResult(item.Count, []byte("png"), nil)
	h.tree.Dispatch(answer)
	h.tree.Dispatch(answer)
	if gotErr != nil || !bytes.Equal(got, []byte("png")) || calls != 1 {
		t.Fatalf("snapshot answered %q, %v after %d callbacks", got, gotErr, calls)
	}

	ref.Snapshot(WebSnapshot{}, func(_ []byte, err error) { gotErr = err })
	item = command(h.commit(), driver.ItemWebCommand)
	h.tree.Dispatch(driver.Event{Kind: driver.EventFiles, Count: item.Count, Text: driver.NoWebSnapshot})
	if ErrorCode(gotErr) != CodeUnavailable {
		t.Errorf("a platform without snapshots answered %v, want CodeUnavailable", gotErr)
	}

	var none Ref
	gotErr = nil
	none.Snapshot(WebSnapshot{}, func(_ []byte, err error) { gotErr = err })
	if gotErr == nil {
		t.Error("a ref with no web view took a snapshot")
	}
}

func TestWebSnapshotRefusedUnderAccess(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.ProvideAccess(allows(func(AccessRequest) bool { return true }))
		return WebView{Ref: &ref, Source: WebHTML("<p>hi</p>", ""), Style: Style{Width: Pt(100), Height: Pt(100)}}
	})
	h.commit()
	var gotErr error
	ref.Snapshot(WebSnapshot{}, func(_ []byte, err error) { gotErr = err })
	if item := command(h.commit(), driver.ItemWebCommand); item != nil && item.WebCommand == driver.WebSnapshotPage {
		t.Fatalf("a web view held to Access asked for a snapshot: %+v", item)
	}
	h.drain()
	if ErrorCode(gotErr) != CodeAccessDenied {
		t.Errorf("a web view held to Access answered %v, want CodeAccessDenied", gotErr)
	}
}
