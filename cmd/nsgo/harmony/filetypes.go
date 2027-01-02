package harmony

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// FileType is a kind of document the app opens.
type FileType struct {
	// Type names it within the app's bundle, where the system has no type of its own for an extension.
	Type string
	// Name describes it.
	Name string
	// Extensions are its files', without dots.
	Extensions []string
	// MIME are media types other apps may name its files by.
	MIME []string
}

// systemTypes are the uniform data types OpenHarmony predefines for the extensions of internal/mimeinfo (docs: application-dev/database/uniform-data-type-list.md).
var systemTypes = map[string]string{
	"3gp": "general.3gpp", "7z": "org.7-zip.7-zip-archive", "aac": "general.aac", "apk": "com.android.apk", "avi": "general.avi",
	"avif": "org.aomedia.avif-image", "bmp": "com.microsoft.bmp", "bz2": "general.bz2-archive", "css": "general.css",
	"csv": "general.comma-separated-values-text", "doc": "com.microsoft.word.doc", "docx": "org.openxmlformats.wordprocessingml.document",
	"epub": "general.epub", "flac": "general.flac", "flv": "com.adobe.flash", "gif": "general.gif", "gz": "org.gnu.gnu-zip-archive",
	"heic": "general.heic", "heif": "general.heif", "htm": "general.html", "html": "general.html", "ics": "general.ics",
	"jpe": "general.jpeg", "jpeg": "general.jpeg", "jpg": "general.jpeg", "js": "general.java-script", "json": "general.json",
	"key": "com.apple.iwork.keynote.key", "log": "general.log", "m4a": "general.mpeg-4-audio", "m4v": "com.apple.m4v",
	"md": "general.markdown", "mkv": "org.matroska.mkv", "mov": "com.apple.quicktime-movie", "mp3": "general.mp3", "mp4": "general.mpeg-4",
	"numbers": "com.apple.iwork.numbers.numbers", "odp": "org.oasis.opendocument.presentation", "ods": "org.oasis.opendocument.spreadsheet",
	"odt": "org.oasis.opendocument.text", "oga": "org.xiph.ogg", "ogg": "general.ogg", "ogv": "general.ogv", "opus": "org.xiph.opus-audio",
	"otf": "general.opentype-font", "pages": "com.apple.iwork.pages.pages", "pdf": "com.adobe.pdf", "png": "general.png",
	"ppt": "com.microsoft.powerpoint.ppt", "pptx": "org.openxmlformats.presentationml.presentation", "rar": "com.rarlab.rar-archive",
	"rtf": "general.rich-text", "svg": "general.svg-image", "tar": "general.tar-archive", "tgz": "org.gnu.gnu-zip-tar-archive",
	"tif": "general.tiff", "tiff": "general.tiff", "ttf": "general.truetype-font", "txt": "general.plain-text",
	"wav": "com.microsoft.waveform-audio", "webm": "org.webmproject.webm", "webp": "com.google.webp", "woff": "org.w3.woff",
	"xls": "com.microsoft.excel.xls", "xlsx": "org.openxmlformats.spreadsheetml.sheet", "xml": "general.xml",
	"xz": "org.tukaani.xz-archive", "yaml": "general.yaml", "yml": "general.yaml", "zip": "general.zip-archive",
}

// The limits past which the system drops all of a bundle's declarations (distributeddatamgr_udmf's UtdCfgsChecker).
const (
	maxTypes      = 50
	maxTypeLength = 127
)

// ownExtensions are f's extensions the system has no type for, as it writes them in a declaration.
func (f FileType) ownExtensions() []string {
	var own []string
	for _, ext := range f.Extensions {
		ext = strings.ToLower(ext)
		if systemTypes[ext] == "" && !slices.Contains(own, "."+ext) {
			own = append(own, "."+ext)
		}
	}
	return own
}

// skillTypes are the types of the documents bundle opens: the system's, the bundle's own declared ones and the media types.
func skillTypes(types []FileType, bundle string) []string {
	var out []string
	add := func(t string) {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	for _, f := range types {
		for _, ext := range f.Extensions {
			if t := systemTypes[strings.ToLower(ext)]; t != "" {
				add(t)
			}
		}
		if len(f.ownExtensions()) > 0 {
			add(bundle + "." + f.Type)
		}
		for _, m := range f.MIME {
			add(m)
		}
	}
	return out
}

// addFileSkill has ability open files of types, as a want's viewData action names them by uri.
func addFileSkill(ability map[string]json.RawMessage, types []string) error {
	type uri struct {
		Scheme      string `json:"scheme"`
		Type        string `json:"type"`
		LinkFeature string `json:"linkFeature"`
	}
	uris := make([]uri, len(types))
	for i, t := range types {
		uris[i] = uri{"file", t, "FileOpen"}
	}
	skill, err := marshalJSONNoEscape(map[string]any{"actions": []string{"ohos.want.action.viewData"}, "uris": uris})
	if err != nil {
		return err
	}
	var skills []json.RawMessage
	if raw, ok := ability["skills"]; ok {
		if err := json.Unmarshal(raw, &skills); err != nil {
			return fmt.Errorf("harmonyos: parse module.json skills: %w", err)
		}
	}
	ability["skills"], err = marshalJSONNoEscape(append(skills, skill))
	return err
}

// typeDeclarations is the utd.json5 declaring bundle's types for extensions the system has none for, or nil. The system installs it with the app and refuses a type whose name does not start with the installed bundle's.
func typeDeclarations(types []FileType, bundle string) ([]byte, error) {
	type declaration struct {
		TypeId             string
		BelongingToTypes   []string
		FilenameExtensions []string
		MIMETypes          []string
		Description        string
		ReferenceURL       string
	}
	var declared []declaration
	for _, f := range types {
		own := f.ownExtensions()
		if len(own) == 0 {
			continue
		}
		d := declaration{TypeId: bundle + "." + f.Type, BelongingToTypes: []string{"general.file"}, FilenameExtensions: own,
			MIMETypes: []string{}, Description: f.Name}
		if len(d.TypeId) > maxTypeLength {
			return nil, fmt.Errorf("harmonyos: file_types %q: the type %s is longer than the %d bytes HarmonyOS takes", f.Name, d.TypeId, maxTypeLength)
		}
		if len(own) > maxTypes {
			return nil, fmt.Errorf("harmonyos: file_types %q: HarmonyOS takes at most %d extensions of its own", f.Name, maxTypes)
		}
		declared = append(declared, d)
	}
	if len(declared) == 0 {
		return nil, nil
	}
	if len(declared) > maxTypes {
		return nil, fmt.Errorf("harmonyos: file_types: HarmonyOS takes at most %d types with extensions of their own, not %d", maxTypes, len(declared))
	}
	return marshalJSONNoEscape(map[string]any{"UniformDataTypeDeclarations": declared})
}
