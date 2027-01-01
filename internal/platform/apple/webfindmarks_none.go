//go:build darwin && (ios || nsgo_appstore)

package apple

import (
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// webFindMarks is empty where App Review looks for private API, on iOS and in a Mac App Store build: WebKit counts and marks matches through private methods alone.
func webFindMarks() []objc.MethodDef { return nil }

func (w *Web) findMarked(driver.WebFind, func(driver.WebFindResult, error)) bool { return false }

func (w *Web) endFind() {}
