package ios

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// mediaTypeCandidates returns the ordered UTI candidates to probe on a
// PHPickerResult's NSItemProvider for kind.
func mediaTypeCandidates(kind driver.MediaKind) []string {
	switch kind {
	case driver.MediaImages:
		return []string{"public.image", "public.item"}
	case driver.MediaVideos:
		return []string{"public.movie", "public.video", "public.item"}
	default:
		return []string{"public.movie", "public.video", "public.image", "public.item"}
	}
}

// selectMediaTypeIdentifier chooses the best UTI to pass to
// loadFileRepresentationForTypeIdentifier:completionHandler:. A photo the
// library also offers as JPEG, such as a HEIC one, loads as JPEG, which other
// platforms and browsers show.
func selectMediaTypeIdentifier(kind driver.MediaKind, hasType func(string) bool, registered []string) string {
	for _, uti := range mediaTypeCandidates(kind) {
		if hasType != nil && hasType(uti) {
			if uti == "public.image" && slices.Contains(registered, "public.jpeg") {
				return "public.jpeg"
			}
			return uti
		}
	}
	for _, uti := range registered {
		if uti != "" {
			return uti
		}
	}
	return "public.item"
}

// mediaStageName chooses a safe, extension-preserving filename for a picked
// media item, preferring suggestedName when present and falling back to srcPath
// or a generated name.
func mediaStageName(srcPath, suggestedName string, index int) string {
	srcBase := filepath.Base(srcPath)
	if srcBase == "." || srcBase == string(filepath.Separator) {
		srcBase = ""
	}
	srcExt := filepath.Ext(srcBase)

	name := strings.TrimSpace(suggestedName)
	if name != "" {
		name = filepath.Base(name)
		if name == "." || name == string(filepath.Separator) {
			name = ""
		}
	}
	if name != "" {
		if filepath.Ext(name) == "" && srcExt != "" {
			name += srcExt
		}
		return name
	}
	if srcBase != "" {
		return srcBase
	}
	return fmt.Sprintf("media-%d%s", index+1, srcExt)
}

// uniqueMediaFilename returns a collision-free filename within used,
// comparing names case-insensitively to match APFS.
func uniqueMediaFilename(name string, used map[string]bool) string {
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

// stagePickedMediaFile streams srcPath into dir under a unique filename so the
// temporary file survives after UIKit's loadFileRepresentation callback returns
// without buffering large videos in RAM.
func stagePickedMediaFile(dir, srcPath, suggestedName string, index int, used map[string]bool, mu *sync.Mutex) (stagedPath, displayName string, err error) {
	if srcPath == "" {
		return "", "", os.ErrNotExist
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	base := mediaStageName(srcPath, suggestedName, index)
	mu.Lock()
	if used == nil {
		used = map[string]bool{}
	}
	unique := uniqueMediaFilename(base, used)
	mu.Unlock()

	src, err := os.Open(srcPath)
	if err != nil {
		return "", "", err
	}
	defer src.Close()

	dstPath := filepath.Join(dir, unique)
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(dstPath)
		return "", "", err
	}
	if err := dst.Close(); err != nil {
		os.Remove(dstPath)
		return "", "", err
	}
	return dstPath, base, nil
}

// pickedMediaEvent answers pick id with the items that loaded, in the order
// picked. When none did, the pick fails with the first error, as an empty
// answer says the user cancelled.
func pickedMediaEvent(id uint32, files []driver.File, errs []error) driver.Event {
	ev := driver.Event{Kind: driver.EventFiles, Count: id}
	if loaded := compactPickedMedia(files); len(loaded) > 0 {
		ev.Data = loaded
		return ev
	}
	ev.Text = "the picked media did not load"
	for _, err := range errs {
		if err != nil && err.Error() != "" {
			ev.Text = err.Error()
			break
		}
	}
	return ev
}

// compactPickedMedia drops failed items (empty Path) while preserving the
// user's selection order.
func compactPickedMedia(files []driver.File) []driver.File {
	out := make([]driver.File, 0, len(files))
	for _, f := range files {
		if f.Path != "" {
			out = append(out, f)
		}
	}
	return out
}
