//go:build !android

package imageload

import (
	"errors"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// readAPKAsset reads an APK's assets, which only Android has: elsewhere
// the zip reader stays out of apps.
func readAPKAsset(string) ([]byte, error) { return nil, errors.ErrUnsupported }

// PeekAPKAsset reads the head of an APK's asset, which only Android has.
func PeekAPKAsset(string, []byte) ([]byte, error) { return nil, errors.ErrUnsupported }

// OpenAPKAsset opens an APK's asset for ranged reads, which only Android has.
func OpenAPKAsset(string) (driver.AssetFile, error) { return nil, errors.ErrUnsupported }
