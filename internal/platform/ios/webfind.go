//go:build ios

package ios

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// findWeb answers a WebFindText command with what WebKit found in the page. tvOS has no web views and answers that it cannot.
func (v *view) findWeb(it *driver.MountItem) {
	engine, count := v.surface.engine, it.Count
	find, _ := it.Data().(*driver.WebFind)
	if v.web == nil || find == nil {
		engine.Dispatch(driver.Event{Kind: driver.EventFiles, Count: count, Text: driver.NoWebFind})
		return
	}
	v.web.Find(*find, func(found driver.WebFindResult, err error) { engine.Dispatch(driver.WebFindAnswer(count, found, err)) })
}
