//go:build !js

package nsgotest

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"go.yaml.in/yaml/v3"
)

// assetRoots are the project's resources directories: those the tool names, one to a line, or those of the nearest nsgo.yaml or go.mod under a plain go test.
func assetRoots() []string {
	if roots := os.Getenv("NSGO_TEST_RESOURCES"); roots != "" {
		return strings.Split(roots, "\n")
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "nsgo.yaml")); err == nil {
			// The tool reports what is wrong with the file.
			var config struct {
				Resources []string `yaml:"resources"`
			}
			if yaml.Unmarshal(data, &config) == nil && len(config.Resources) > 0 {
				for i, root := range config.Resources {
					if !filepath.IsAbs(root) {
						config.Resources[i] = filepath.Join(dir, root)
					}
				}
				return config.Resources
			}
			break
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
	return []string{filepath.Join(dir, "resources")}
}

// assetRoot is the one of roots that holds path, or the last, whose error then says that none does.
func assetRoot(roots []string, path string) string {
	last := len(roots) - 1
	for _, root := range roots[:last] {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err == nil {
			return root
		}
	}
	return roots[last]
}

// assetReader locates the project resources for a headless app. The
// tool names the project when testing across multiple Go packages.
func assetReader() func(context.Context, string) ([]byte, error) {
	roots := assetRoots()
	if len(roots) == 0 {
		return nil
	}
	return func(ctx context.Context, path string) ([]byte, error) {
		return driver.ReadAssetFile(ctx, assetRoot(roots, path), path)
	}
}

// assetReaderProgress locates the project resources for a headless app and
// reports chunked byte progress to Scope.ReadAssetWith.
func assetReaderProgress() func(context.Context, string, func(loaded, total int64)) ([]byte, error) {
	roots := assetRoots()
	if len(roots) == 0 {
		return nil
	}
	return func(ctx context.Context, path string, progress func(loaded, total int64)) ([]byte, error) {
		return driver.ReadAssetFileProgress(ctx, assetRoot(roots, path), path, progress)
	}
}

// assetOpener locates the project resources for a headless app's Scope.OpenAsset.
func assetOpener() func(context.Context, string) (driver.AssetFile, error) {
	roots := assetRoots()
	if len(roots) == 0 {
		return nil
	}
	return func(ctx context.Context, path string) (driver.AssetFile, error) {
		return driver.OpenAssetFile(ctx, assetRoot(roots, path), path)
	}
}
