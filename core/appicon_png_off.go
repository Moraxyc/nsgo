//go:build !(darwin && !ios) && !windows && !nsgotest && !nsgocheck

package core

// checkAppIcon refuses every image on the targets where Env.CanSetAppIcon is always false. They leave image/png out, whose init keeps its decoder in every app that imports it.
func checkAppIcon([]byte) error { return ErrAppIconUnsupported }
