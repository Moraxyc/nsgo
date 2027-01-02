//go:build ios

package watchos

import (
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// symbols measures SF Symbols with watchOS's UIImage, which the host's
// SwiftUI Image(systemName:) draws alike.
var symbols = &apple.SymbolKit{
	Configuration: "UIImageSymbolConfiguration",
	Weight:        func(w driver.FontWeight) any { return apple.UISymbolWeight(w) },
	Measure:       apple.MeasureUISymbol,
}

var loadUIKit = sync.OnceFunc(func() {
	// SwiftUI links UIKit on watchOS; a test host may not have loaded it yet.
	_, _ = purego.Dlopen("/System/Library/Frameworks/UIKit.framework/UIKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
})

// MeasureSymbol implements driver.Symbols, which shows core.Icon's Symbol
// natively in the host (driver.SymbolComponent).
func (*surface) MeasureSymbol(c driver.SymbolConfig) (driver.SymbolMetrics, bool) {
	loadUIKit()
	return symbols.MeasureSymbol(c)
}

// configureNative shows a SymbolComponent's config in the host; watchOS
// has no other native components, reporting errors.ErrUnsupported for them.
func (s *surface) configureNative(v *view, c *driver.NativeConfig) {
	if c == nil {
		return
	}
	if c.Component != driver.SymbolComponent {
		v.report(unsupportedNativeEvent(v.id))
		return
	}
	config, ok := c.Props["symbol"].(driver.SymbolConfig)
	if !ok {
		return
	}
	v.symbol = &config
	m, _ := s.MeasureSymbol(config)
	s.w.symbol(v.hostID, config, m.Size)
}

// nativeCommand runs a SymbolComponent's "play".
func (s *surface) nativeCommand(v *view, name string, data any) {
	if effect, ok := symbolPlay(name, data); ok && v.symbol != nil {
		s.w.playSymbol(v.hostID, effect)
	}
}
