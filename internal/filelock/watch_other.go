//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package filelock

import "errors"

func watchFiles(dir string, names []string, onChange func()) (func(), error) {
	return func() {}, errors.ErrUnsupported
}
