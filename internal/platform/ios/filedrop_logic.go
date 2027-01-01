package ios

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// nonFileDropTypes are Uniform Type Identifiers that represent inline text,
// web links, or internal NSGo view drags rather than dropped files or media.
var nonFileDropTypes = map[string]bool{
	"nsgo.view":                        true,
	"public.text":                      true,
	"public.plain-text":                true,
	"public.utf8-plain-text":           true,
	"public.utf16-plain-text":          true,
	"public.utf16-external-plain-text": true,
	"public.rtf":                       true,
	"public.html":                      true,
	"public.url":                       true,
	"public.url-name":                  true,
	"com.apple.flat-rtfd":              true,
	"com.apple.uikit.attributedstring": true,
}

// preferredFileDropTypes are checked in order when an item provider conforms to
// multiple Uniform Type Identifiers. public.file-url is intentionally omitted:
// calling loadFileRepresentationForTypeIdentifier:@"public.file-url" yields a
// binary plist of the serialized NSURL rather than the target file's contents.
var preferredFileDropTypes = []string{
	"public.image",
	"public.movie",
	"public.audio",
	"com.adobe.pdf",
	"public.archive",
}

// dropTypeIdentifier selects the best Uniform Type Identifier to load as a
// file representation from an item provider's registered type identifiers.
// It returns "" for drags that carry only inline text, web links, or internal
// NSGo view-drag markers.
func dropTypeIdentifier(utis []string) string {
	if len(utis) == 0 {
		return ""
	}
	if slices.Contains(utis, "nsgo.view") {
		return ""
	}
	for _, pref := range preferredFileDropTypes {
		if slices.Contains(utis, pref) {
			return pref
		}
	}
	hasFileURL := slices.Contains(utis, "public.file-url")
	for _, uti := range utis {
		if uti == "" || uti == "public.file-url" || nonFileDropTypes[uti] {
			continue
		}
		// Skip internal UIKit / WebKit drag metadata types.
		if strings.HasPrefix(uti, "com.apple.uikit.") || strings.HasPrefix(uti, "com.apple.WebKit.") {
			continue
		}
		return uti
	}
	// A dragged file from the Files app (such as a .txt or .rtf document) carries
	// public.file-url alongside a text UTI. Load the concrete text representation
	// (or public.item) instead of public.file-url so UIKit provides the file bytes
	// rather than a serialized NSURL plist.
	if hasFileURL {
		for _, uti := range utis {
			if uti == "" || uti == "public.file-url" || uti == "public.url" || uti == "public.url-name" || uti == "nsgo.view" {
				continue
			}
			if strings.HasPrefix(uti, "com.apple.uikit.") || strings.HasPrefix(uti, "com.apple.WebKit.") {
				continue
			}
			return uti
		}
		return "public.item"
	}
	return ""
}

// sessionHasFileDropTypes reports whether any dragged item in a session has a
// file or media type suitable for OnFileDrop.
func sessionHasFileDropTypes(items [][]string) bool {
	for _, utis := range items {
		if dropTypeIdentifier(utis) != "" {
			return true
		}
	}
	return false
}

// newDropBatchDir creates a unique batch directory under <baseTempDir>/nsgo-drop/.
func newDropBatchDir(baseTempDir string) (string, error) {
	root := filepath.Join(baseTempDir, "nsgo-drop")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "drop-*")
}

// canonicalExt normalizes case and common extension spelling aliases so a
// suggested name like "photo.jpeg" does not get a redundant ".jpg" suffix.
func canonicalExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpeg", ".jpe":
		return ".jpg"
	case ".tiff":
		return ".tif"
	case ".htm":
		return ".html"
	case ".yml":
		return ".yaml"
	case ".markdown":
		return ".md"
	case ".heif":
		// Intentional: iOS uses public.heic / public.heif interchangeably for
		// HEIF-container photos from Photos and Files, so treat them as
		// equivalent here to avoid double-suffixing names like "shot.heif.heic".
		return ".heic"
	case ".qt":
		return ".mov"
	default:
		return strings.ToLower(ext)
	}
}

// appendSourceExt preserves srcExt on name when name does not already end with
// an equivalent extension. NSItemProvider.suggestedName typically omits the file
// extension while still containing dots (such as iOS screenshot timestamps
// "Screenshot 2026-12-26 at 23.21.01"), where filepath.Ext returns ".01".
func appendSourceExt(name, srcExt string) string {
	if srcExt == "" || srcExt == "." {
		return name
	}
	if canonicalExt(filepath.Ext(name)) == canonicalExt(srcExt) {
		return name
	}
	if trimmed := strings.TrimRight(name, "."); trimmed != "" {
		name = trimmed
	}
	return name + srcExt
}

// sanitizeDropName cleans a filename for staging into a flat batch directory,
// falling back to srcPath's base name and preserving srcPath's extension when
// suggestedName is empty or lacks an equivalent extension.
func sanitizeDropName(srcPath, suggestedName string) string {
	srcBase := filepath.Base(srcPath)
	srcExt := filepath.Ext(srcBase)

	name := strings.TrimSpace(suggestedName)
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "\x00", "")
	if name == "" || name == "." || name == ".." {
		name = srcBase
	}
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	return appendSourceExt(name, srcExt)
}

// uniqueDropName returns a collision-free filename within a single drop batch,
// comparing names case-insensitively to match APFS.
func uniqueDropName(name string, used map[string]bool) string {
	if used == nil {
		return name
	}
	key := strings.ToLower(name)
	if !used[key] {
		used[key] = true
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d%s", stem, n, ext)
		ckey := strings.ToLower(candidate)
		if !used[ckey] {
			used[ckey] = true
			return candidate
		}
	}
}

// stageDroppedFile copies srcPath into batchDir under a sanitized, unique name
// and returns its file:// URL.
func stageDroppedFile(batchDir, srcPath, suggestedName string, used map[string]bool) (string, error) {
	if srcPath == "" {
		return "", os.ErrNotExist
	}
	name := uniqueDropName(sanitizeDropName(srcPath, suggestedName), used)
	dstPath := filepath.Join(batchDir, name)

	in, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer in.Close()

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dstPath)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dstPath)
		return "", err
	}
	return (&url.URL{Scheme: "file", Path: dstPath}).String(), nil
}
