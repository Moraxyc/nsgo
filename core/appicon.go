package core

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ErrAppIconUnsupported is SetAppIcon's error where the platform cannot change the running app's icon (Env.CanSetAppIcon).
var ErrAppIconUnsupported = fmt.Errorf("nsgo: changing the app icon needs macOS or Windows: %w", errors.ErrUnsupported)

// SetAppIcon is the core's part of desktop.SetAppIcon, which apps use: it
// shows the PNG image as the running app's icon, and an empty one the
// packaged icon again. An image that does not decode returns an error and
// leaves the icon as it was, as does a platform that cannot change it.
func (cx *Scope) SetAppIcon(image []byte) error {
	if cx.rt.windows == nil || !cx.Env().CanSetAppIcon() {
		return ErrAppIconUnsupported
	}
	if len(image) > 0 {
		if err := checkAppIcon(image); err != nil {
			return err
		}
		image = bytes.Clone(image)
	}
	cx.rt.app(driver.NewAppIconItem(image))
	return nil
}
