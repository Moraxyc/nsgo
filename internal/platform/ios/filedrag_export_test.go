//go:build ios && !tvos && nsgotest

package ios

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// FileDragForTest is what UIKit learns of the system drag it would start on a view.
type FileDragForTest struct {
	Items      int        // the UIDragItems the session begins with
	Types      [][]string // each item's registered type identifiers
	StaysInApp bool
	Drops      []string // the type OnFileDrop loads each item as

	providers []objc.ID
	delegate  objc.ID
	drag      objc.ID
}

// BeginFileDragForTest asks the drag interaction of the mounted view id for its session's items, as UIKit does once the view is held; ok is false for a view without one.
func BeginFileDragForTest(id driver.NodeID) (d *FileDragForTest, ok bool) {
	onMainSync(func() {
		if runner == nil || int(id) >= len(runner.views) || runner.views[id] == nil || runner.views[id].viewDrag == 0 {
			return
		}
		v := runner.views[id]
		d = &FileDragForTest{delegate: v.viewDrag.Send(sel("delegate")), drag: v.viewDrag}
		none := objc.ID(0)
		apple.ForEach(d.delegate.Send(sel("dragInteraction:itemsForBeginningSession:"), d.drag, none), func(item objc.ID) {
			p := item.Send(sel("itemProvider")).Send(sel("retain"))
			var types []string
			apple.ForEach(p.Send(sel("registeredTypeIdentifiers")), func(t objc.ID) { types = append(types, apple.GoString(t)) })
			d.providers = append(d.providers, p)
			d.Types = append(d.Types, types)
			d.Drops = append(d.Drops, providerDropType(p))
			d.Items++
		})
		d.StaysInApp = objc.Send[bool](d.delegate, sel("dragInteraction:sessionIsRestrictedToDraggingApplication:"), d.drag, none)
		ok = true
	})
	return d, ok
}

// Load reads item i as another app does after the drop, returning the name and the content of the copy it receives.
func (d *FileDragForTest) Load(i int) (name, content string, err error) {
	done := make(chan struct{})
	receive := objcblock.New(func(_ objc.Block, url, failure objc.ID) {
		defer close(done)
		if url == 0 {
			err = errors.New(apple.GoString(failure.Send(sel("description"))))
			return
		}
		path := apple.GoString(url.Send(sel("path")))
		var data []byte
		data, err = os.ReadFile(path)
		name, content = filepath.Base(path), string(data)
	})
	defer receive.Release()
	onMainSync(func() {
		d.providers[i].Send(sel("loadFileRepresentationForTypeIdentifier:completionHandler:"), apple.NSString(d.Types[i][0]), receive)
	})
	<-done
	return name, content, err
}

// End ends the session with the UIDropOperation the destination took.
func (d *FileDragForTest) End(op int) {
	onMainSync(func() {
		d.delegate.Send(sel("dragInteraction:session:didEndWithOperation:"), d.drag, objc.ID(0), op)
		for _, p := range d.providers {
			p.Send(selRelease)
		}
		d.providers = nil
	})
}
