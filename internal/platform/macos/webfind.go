//go:build darwin && !ios

package macos

import (
	"errors"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// findWeb answers a WebFindText command with what WebKit found in the page.
func (v *view) findWeb(it *driver.MountItem) {
	engine, count := v.surface.engine, it.Count
	find, _ := it.Data().(*driver.WebFind)
	if v.web == nil || find == nil {
		engine.Dispatch(driver.WebFindAnswer(count, driver.WebFindResult{}, errors.New("macos: the view shows no web page")))
		return
	}
	v.web.Find(*find, func(found driver.WebFindResult, err error) { engine.Dispatch(driver.WebFindAnswer(count, found, err)) })
}
