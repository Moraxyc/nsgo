package main

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/harmony"
	"github.com/nsgo-dev/nsgo/internal/mimeinfo"
)

// androidUnknownType is the type Android gives a file whose extension its table lacks.
const androidUnknownType = "application/octet-stream"

// androidExtensionTypes are the types Android gives files of internal/mimeinfo's extensions where they differ from it, as its versions 10 to 16 do (frameworks/base's android.mime.types over external/mime-support's mime.types).
var androidExtensionTypes = map[string][]string{
	"avi": {"video/avi"}, "bmp": {"image/x-ms-bmp"}, "bz2": {androidUnknownType}, "csv": {"text/comma-separated-values"},
	"js": {"application/javascript"}, "key": {"application/pgp-keys"}, "log": {androidUnknownType}, "m4a": {"audio/mpeg"},
	"mjs": {"application/javascript"}, "numbers": {androidUnknownType, "application/vnd.apple.numbers"}, "opus": {"audio/ogg"},
	"otf": {"font/ttf"}, "pages": {androidUnknownType, "application/vnd.apple.pages"}, "rar": {"application/rar"}, "rtf": {"text/rtf"},
	"tgz": {"application/x-gtar-compressed"}, "wav": {"audio/x-wav"}, "weba": {androidUnknownType}, "xml": {"text/xml"},
	"yaml": {androidUnknownType}, "yml": {androidUnknownType},
}

// androidFileTypes are the media types an Android package opens. An intent
// filter cannot match a document's name, as a content URI need not hold it,
// so an entry takes its own types and those Android gives its extensions,
// which for one Android does not know is that of every unknown file.
func (p *project) androidFileTypes() []string {
	var types []string
	add := func(media ...string) {
		for _, m := range media {
			if !slices.Contains(types, m) {
				types = append(types, m)
			}
		}
	}
	for _, f := range p.FileTypes {
		if !f.On("android") || f.Folders {
			continue
		}
		add(f.MIME...)
		for _, ext := range f.Extensions {
			ext = strings.ToLower(ext)
			if m := mimeinfo.ForExtension(ext); m != "" {
				add(m)
				add(androidExtensionTypes[ext]...)
			} else {
				add(androidUnknownType)
			}
		}
	}
	return types
}

// harmonyFileTypes are the documents a HarmonyOS package opens.
func (p *project) harmonyFileTypes() []harmony.FileType {
	var types []harmony.FileType
	for _, f := range p.FileTypes {
		if !f.On("harmonyos") || f.Folders {
			continue
		}
		name, owned := strings.CutPrefix(f.ID, p.ID+".")
		if !owned {
			// Apart from the app's own type of the same name.
			name = "imported." + f.ID
		}
		types = append(types, harmony.FileType{Type: name, Name: f.Name, Extensions: f.Extensions, MIME: f.MIME})
	}
	return types
}
