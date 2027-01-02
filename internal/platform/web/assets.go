//go:build js && wasm

package web

import (
	"context"
	"io/fs"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

func readAsset(ctx context.Context, path string) ([]byte, error) {
	return readAssetProgress(ctx, path, nil)
}

func readAssetProgress(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
	base, name, err := assetLocation(path)
	if err != nil {
		return nil, err
	}
	return imageload.FetchAssetProgress(ctx, base, name, progress)
}

func openAsset(ctx context.Context, path string) (driver.AssetFile, error) {
	base, name, err := assetLocation(path)
	if err != nil {
		return nil, err
	}
	return imageload.OpenWebAsset(ctx, base, name)
}

// assetLocation returns the URL the app's files are under and path's name
// there, which a published site takes from the file's content.
func assetLocation(path string) (base, name string, err error) {
	if resourceNames != nil {
		name, ok := resourceNames[path]
		if !ok {
			return "", "", fs.ErrNotExist
		}
		path = name
	}
	base = resourceBase
	if base == "" {
		base = js.Global().Get("document").Get("baseURI").String()
	}
	return base, path, nil
}
